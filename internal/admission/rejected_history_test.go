package admission_test

import (
	"context"
	"database/sql/driver"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"gonn/internal/admissionstate"
	"gonn/internal/counters"
	"gonn/internal/metadata"
	"gonn/internal/nntpwire"
	"gonn/internal/site"
	"gonn/internal/spool"
)

// offer is the disposition of an offer that reserves nothing, as a CHECK is.
func (s *transferSite) offer(id string) counters.TransferDisposition {
	s.t.Helper()
	disposition, _ := s.service.Offer(s.t.Context(), id, false)
	return disposition
}

// rejection is an article a peer transfers and gonn does not take.
type rejection struct {
	name string
	raw  func(s *transferSite, id string) string
	// reason is in the error of the first transfer.
	reason string
}

// replaced is a good article for a carried group with one change.
func replaced(old, new string) func(*transferSite, string) string {
	return func(s *transferSite, id string) string {
		return strings.Replace(transferArticle(transferGroup, id, s.date("Date", 0)), old, new, 1)
	}
}

// in is a good article for newsgroups, dated ahead of the arrival.
func in(newsgroups string, ahead time.Duration) func(*transferSite, string) string {
	return func(s *transferSite, id string) string {
		return transferArticle(newsgroups, id, s.date("Date", ahead))
	}
}

// A decision against an article is final: its Message-ID enters history
// without a body before the transfer ends, so the next offer is refused.
func TestFileRemembersFinalRejections(t *testing.T) {
	s := newTransferSite(t)
	settings := site.DefaultArticleSettings()
	// Larger than the cycbuff, so that an article can fit the one limit and
	// not the other.
	settings.MaxBytes = 2 << 20
	s.service.PublishArticles(settings)
	for i, c := range []rejection{
		{"no carried group", in("other.group", 0), "no carried newsgroup"},
		{"unapproved", in(transferModeratedGroup, 0), "no Approved header"},
		{"too old", in(transferGroup, -settings.HistoryWindow-time.Second), "older than the posting cutoff"},
		{"future", in(transferGroup, 48*time.Hour), "24 hours in the future"},
		{"too large", replaced("body\r\n", strings.Repeat("x", 2<<20)+"\r\n"), "exceeds the size limit"},
		{"larger than the buffer", replaced("body\r\n", strings.Repeat("x", 1<<20)+"\r\n"), "does not fit in buffer"},
		{"Path names the site", replaced("Path: ", "Path: news.example!"), "Path already names this site"},
		{"invalid field", replaced("From: Poster <poster@example.net>", "From: nobody"), "invalid From header"},
		{"malformed field", replaced("Subject: ", "Subject : "), "malformed article header name"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s.now = s.now.Add(time.Second)
			id := "<final-" + string(rune('a'+i)) + "@example.net>"
			disposition, release := s.service.Offer(t.Context(), id, true)
			if disposition != counters.TransferWanted {
				t.Fatalf("offer = %v, want wanted", disposition)
			}
			got, err := s.fileRaw(id, c.raw(s, id))
			if got != counters.TransferRejected && got != counters.TransferRefused || err == nil || !strings.Contains(err.Error(), c.reason) {
				t.Fatalf("File = %v, %v; want a rejection for %q", got, err, c.reason)
			}
			entry, err := s.history.Lookup(t.Context(), id)
			if err != nil || entry.Body != nil || !entry.ArrivedAt.Equal(s.now) {
				t.Fatalf("history before the release = %+v, %v; want an entry without a body, arrived now", entry, err)
			}
			release()
			refused := s.service.Counters().Refused
			if got := s.offer(id); got != counters.TransferRefused {
				t.Fatalf("second offer = %v, want refused", got)
			}
			if got := s.service.Counters().Refused; got != refused+1 {
				t.Fatalf("refused = %d after the second offer, want %d", got, refused+1)
			}
		})
	}
	// The first transfers count as before: the loop is refused, the others
	// are rejected.
	if got := s.service.Counters(); got.Rejected != 8 {
		t.Fatalf("rejected = %d, want 8", got.Rejected)
	}
}

// What arrived was not the offered article, or is one bad copy of it: a
// good one is still wanted, and accepted.
func TestFileForgetsRejectedCopies(t *testing.T) {
	s := newTransferSite(t)
	for i, c := range []rejection{
		{"another Message-ID", replaced("Message-ID: <", "Message-ID: <x"), "differs from offer"},
		{"another Message-ID, invalid field", func(s *transferSite, id string) string {
			return strings.Replace(replaced("Message-ID: <", "Message-ID: <x")(s, id), "Subject: ", "Subject : ", 1)
		}, "malformed article header name"},
		{"no Message-ID", replaced("Message-ID: ", "X-ID: "), "expected one Message-Id header"},
		{"invalid Message-ID", replaced("Message-ID: <", "Message-ID: "), "invalid Message-ID header"},
		{"no Path", replaced("Path: ", "X-Path: "), "expected one Path header"},
		{"invalid Path", replaced("!not-for-mail", "!host.example"), "invalid Path tail"},
		{"invalid Path and field", func(s *transferSite, id string) string {
			return strings.Replace(replaced("!not-for-mail", "!host.example")(s, id), "From: Poster <poster@example.net>", "From: nobody", 1)
		}, "invalid From header"},
		{"no end of the header", replaced("\r\n\r\nbody", ""), "missing header and body separator"},
	} {
		t.Run(c.name, func(t *testing.T) {
			id := "<copy-" + string(rune('a'+i)) + "@example.net>"
			if got, err := s.fileRaw(id, c.raw(s, id)); got != counters.TransferRejected || err == nil || !strings.Contains(err.Error(), c.reason) {
				t.Fatalf("File = %v, %v; want rejected for %q", got, err, c.reason)
			}
			if got := s.offer(id); got != counters.TransferWanted {
				t.Fatalf("second offer = %v, want wanted", got)
			}
			if got, err := s.file(id, s.date("Date", 0)); got != counters.TransferAccepted {
				t.Fatalf("good copy = %v, %v; want accepted", got, err)
			}
		})
	}
}

// An article too large for the buffer whose turn it is, but not for another
// of the same metabuf, is still wanted: it fits on the other's turn.
func TestFileForgetsArticlesAnotherBufferCouldHold(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "storage"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := spool.Create(filepath.Join(dir, "storage", "large.cycbuff"), 2<<20); err != nil {
		t.Fatal(err)
	}
	const config = "buffers:\n  - {name: default, size: 1MiB}\n  - {name: large, size: 2MiB}\n" +
		"metabufs:\n  - {name: default, members: [default, large]}\n" +
		"rules:\n  - {name: default, groups: '*', to: default}\n"
	if err := os.WriteFile(filepath.Join(dir, "storage.yaml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	s := newTransferSiteIn(t, dir, metadata.Options{})
	settings := site.DefaultArticleSettings()
	settings.MaxBytes = 4 << 20
	s.service.PublishArticles(settings)
	for _, c := range []struct {
		id   string
		size int
		want counters.TransferDisposition
	}{
		{"<fits-large@example.net>", 3 << 19, counters.TransferWanted},
		{"<fits-none@example.net>", 3 << 20, counters.TransferRefused},
	} {
		raw := replaced("body\r\n", strings.Repeat("x", c.size)+"\r\n")(s, c.id)
		if got, err := s.fileRaw(c.id, raw); got != counters.TransferRejected || !errors.Is(err, spool.ErrRecordDoesNotFit) {
			t.Fatalf("%s = %v, %v; want rejected as too large for the buffer", c.id, got, err)
		}
		if got := s.offer(c.id); got != c.want {
			t.Errorf("second offer of %s = %v, want %v", c.id, got, c.want)
		}
	}
}

// An article rejected while it was read is remembered if it was too large,
// and not if it was framed badly: that was not the article offered.
func TestRejectTransferRemembersOversizedArticles(t *testing.T) {
	s := newTransferSite(t)
	const large, framing = "<large@example.net>", "<framing@example.net>"
	s.service.RejectTransfer(t.Context(), large, nntpwire.ErrArticleTooLarge)
	s.service.RejectTransfer(t.Context(), framing, nntpwire.ErrArticleFraming)
	if got := s.offer(large); got != counters.TransferRefused {
		t.Errorf("offer after too large = %v, want refused", got)
	}
	if got := s.offer(framing); got != counters.TransferWanted {
		t.Errorf("offer after bad framing = %v, want wanted", got)
	}
}

// The entry of a rejected article expires one history window after its
// arrival, whatever the article's own date is.
func TestExpiryOfRejectedArticlesFollowsTheirArrival(t *testing.T) {
	s := newTransferSite(t)
	window := site.DefaultArticleSettings().HistoryWindow
	arrived := s.now
	ids := map[string]time.Duration{"<old@example.net>": -2 * window, "<future@example.net>": 2 * window}
	for id, ahead := range ids {
		if got, err := s.file(id, s.date("Date", ahead)); got != counters.TransferRejected {
			t.Fatalf("%s = %v, %v; want rejected", id, got, err)
		}
	}
	for _, c := range []struct {
		after time.Duration
		want  counters.TransferDisposition
	}{{window, counters.TransferRefused}, {window + time.Second, counters.TransferWanted}} {
		s.now = arrived.Add(c.after)
		if _, err := s.service.Expire(t.Context(), s.now); err != nil {
			t.Fatal(err)
		}
		for id := range ids {
			if got := s.offer(id); got != c.want {
				t.Errorf("offer of %s %v after its arrival = %v, want %v", id, c.after, got, c.want)
			}
		}
	}
}

// failingCommits is a metadata connector whose commits fail with the errno
// set, as on a full or a failing disk.
type failingCommits struct {
	driver.Connector
	errno atomic.Int64
}

func (f *failingCommits) wrap(base driver.Connector) driver.Connector {
	f.Connector = base
	return f
}

func (f *failingCommits) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := f.Connector.Connect(ctx)
	return failingConn{conn, f}, err
}

type failingConn struct {
	driver.Conn
	faults *failingCommits
}

func (c failingConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
}

func (c failingConn) BeginTx(ctx context.Context, options driver.TxOptions) (driver.Tx, error) {
	tx, err := c.Conn.(driver.ConnBeginTx).BeginTx(ctx, options)
	return failingTx{tx, c.faults}, err
}

type failingTx struct {
	driver.Tx
	faults *failingCommits
}

func (t failingTx) Commit() error {
	if errno := syscall.Errno(t.faults.errno.Load()); errno != 0 {
		return errors.Join(errno, t.Tx.Rollback())
	}
	return t.Tx.Commit()
}

// If the entry cannot be written, the peer still gets the rejection, and
// the failure changes the admission state as that of a filing does.
func TestRejectionWithAFailingMetadataDatabase(t *testing.T) {
	faults := &failingCommits{}
	s := newTransferSiteOn(t, metadata.Options{Connector: faults.wrap})
	reject := func(id string) {
		t.Helper()
		if got, err := s.fileIn("other.group", id, s.date("Date", 0)); got != counters.TransferRejected || !strings.Contains(err.Error(), "no carried newsgroup") {
			t.Fatalf("%s = %v, %v; want rejected for its group", id, got, err)
		}
	}
	state := func(want admissionstate.State) {
		t.Helper()
		if got := s.service.Counters().Admission.State; got != want {
			t.Fatalf("admission state = %v, want %v", got, want)
		}
	}
	const id = "<unwritten@example.net>"
	faults.errno.Store(int64(syscall.ENOSPC))
	reject(id)
	state(admissionstate.DiskFull)
	if got := s.offer(id); got != counters.TransferWanted {
		t.Fatalf("offer after the failed write = %v, want wanted", got)
	}
	faults.errno.Store(0)
	reject(id)
	state(admissionstate.Running)
	if got := s.offer(id); got != counters.TransferRefused {
		t.Fatalf("offer after the write = %v, want refused", got)
	}
	faults.errno.Store(int64(syscall.EIO))
	reject("<failed@example.net>")
	state(admissionstate.Failed)
}
