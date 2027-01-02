package admission_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/nntpwire"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/spool"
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
			if known, article := articlestest.Lookup(t, s.history, id); !known || article != nil {
				t.Fatalf("before the release: known %v, article %+v; want history without a body", known, article)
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
	s := newTransferSiteIn(t, dir, articles.Options{})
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

// An article rejected while it was read is remembered if it was too large and its
// header has the offered Message-ID. Otherwise, and if it was framed badly, it was
// not the article offered.
func TestRejectTransferRemembersOversizedArticles(t *testing.T) {
	s := newTransferSite(t)
	header := func(id, path string) error {
		raw := strings.Replace(transferArticle(transferGroup, id, s.date("Date", 0)), "Path: ", path, 1)
		return &nntpwire.TooLargeError{Header: []byte(raw[:strings.Index(raw, "\r\n\r\n")+4])}
	}
	for id, c := range map[string]struct {
		err  error
		want counters.TransferDisposition
	}{
		"<large@example.net>":     {header("<large@example.net>", "Path: "), counters.TransferRefused},
		"<other@example.net>":     {header("<large@example.net>", "Path: "), counters.TransferWanted},
		"<path@example.net>":      {header("<path@example.net>", "X-Path: "), counters.TransferWanted},
		"<no-header@example.net>": {&nntpwire.TooLargeError{}, counters.TransferWanted},
		"<framing@example.net>":   {nntpwire.ErrArticleFraming, counters.TransferWanted},
		"<end@example.net>":       {nntpwire.ErrArticleEnd, counters.TransferWanted},
	} {
		s.service.RejectTransfer(t.Context(), id, c.err)
		if got := s.offer(id); got != c.want {
			t.Errorf("offer of %s after %v = %v, want %v", id, c.err, got, c.want)
		}
	}
}

// A rejected article is remembered by its arrival, whatever its own date is:
// for one history window, and at most eight days longer.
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
	}{{window, counters.TransferRefused}, {window + 8*24*time.Hour, counters.TransferWanted}} {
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

// If the entry cannot be written, the peer still gets the rejection. The
// admission state follows the store.
func TestRejectionWithAFailingArticleStore(t *testing.T) {
	t.Parallel()
	var full, broken atomic.Bool
	s := newTransferSiteOn(t, articles.Options{Faults: articles.Faults{
		Free: func(string) (uint64, error) {
			if full.Load() {
				return 0, nil
			}
			return 1 << 40, nil
		},
		Write: func(string) error {
			if broken.Load() {
				return syscall.EIO
			}
			return nil
		},
	}})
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
	// The store looks at the free space twice a second.
	noticed := func(want articles.State) {
		t.Helper()
		for began := time.Now(); ; time.Sleep(time.Millisecond) {
			if got, _ := s.history.State(); got == want {
				return
			} else if time.Since(began) > 10*time.Second {
				t.Fatalf("article store is %v, want %v", got, want)
			}
		}
	}
	const id = "<unwritten@example.net>"
	full.Store(true)
	noticed(articles.Full)
	reject(id)
	state(admissionstate.DiskFull)
	if got := s.offer(id); got != counters.TransferDeferred {
		t.Fatalf("offer on a full disk = %v, want deferred", got)
	}
	full.Store(false)
	noticed(articles.Running)
	if got := s.offer(id); got != counters.TransferWanted {
		t.Fatalf("offer after the failed write = %v, want wanted", got)
	}
	reject(id)
	state(admissionstate.Running)
	if got := s.offer(id); got != counters.TransferRefused {
		t.Fatalf("offer after the write = %v, want refused", got)
	}
	broken.Store(true)
	reject("<failed@example.net>")
	state(admissionstate.Failed)
}
