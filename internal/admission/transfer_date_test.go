package admission_test

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/spool"
	"github.com/isotopp/gonn/internal/storage"
)

// transferSite is an admission service with storage, two carried groups,
// one of them moderated, and a fixed clock, for filing transferred articles.
type transferSite struct {
	t       *testing.T
	history *articles.Store
	service *admission.Service
	now     time.Time
}

const (
	transferGroup          = "local.test"
	transferModeratedGroup = "local.moderated"
)

func newTransferSite(t *testing.T) *transferSite {
	t.Helper()
	return newTransferSiteOn(t, articles.Options{})
}

// newTransferSiteOn is newTransferSite with options for the article store.
func newTransferSiteOn(t *testing.T, options articles.Options) *transferSite {
	t.Helper()
	return newTransferSiteIn(t, t.TempDir(), options)
}

// newTransferSiteIn is newTransferSiteOn in dir, which may hold a
// storage.yaml. Its storage directory gets the default cycbuff.
func newTransferSiteIn(t *testing.T, dir string, options articles.Options) *transferSite {
	t.Helper()
	return newTransferSiteWith(t, dir, options, discardDelivery{})
}

// newTransferSiteWith is newTransferSiteIn with a delivery.
func newTransferSiteWith(t *testing.T, dir string, options articles.Options, delivery admission.Delivery, change ...func(*admission.Options)) *transferSite {
	t.Helper()
	storageDir := filepath.Join(dir, "storage")
	if err := os.MkdirAll(storageDir, 0700); err != nil {
		t.Fatal(err)
	}
	controls, err := metadata.Open(t.Context(), filepath.Join(storageDir, metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controls.Close() })
	history := articlestest.Open(t, storageDir, options)
	if err := spool.Create(filepath.Join(storageDir, "default.cycbuff"), 1<<20); err != nil {
		t.Fatal(err)
	}
	manager, err := storage.Open(dir, storageDir, spool.Options{}, history)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	catalogue, err := groups.NewCatalogue([]groups.Group{{Name: transferGroup}, {Name: transferModeratedGroup, Moderated: true}})
	if err != nil {
		t.Fatal(err)
	}
	s := &transferSite{t: t, history: history, now: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)}
	service := admission.Options{
		Site: dir, History: history, Controls: controls, Storage: manager, Delivery: delivery, Articles: site.DefaultArticleSettings(),
		Groups: catalogue, Now: func() time.Time { return s.now },
	}
	for _, change := range change {
		change(&service)
	}
	s.service = admission.New(service)
	return s
}

// file files an article with the given extra date headers from a peer.
func (s *transferSite) file(id, dates string) (counters.TransferDisposition, error) {
	s.t.Helper()
	return s.fileIn(transferGroup, id, dates)
}

// fileIn files an article to the given newsgroups with the given extra
// headers from a peer.
func (s *transferSite) fileIn(newsgroups, id, headers string) (counters.TransferDisposition, error) {
	s.t.Helper()
	return s.fileRaw(id, transferArticle(newsgroups, id, headers))
}

func transferArticle(newsgroups, id, headers string) string {
	return "Path: upstream.example!not-for-mail\r\n" +
		"From: Poster <poster@example.net>\r\n" +
		"Newsgroups: " + newsgroups + "\r\n" +
		"Subject: Transfer test\r\n" +
		"Message-ID: " + id + "\r\n" +
		headers + "\r\nbody\r\n"
}

// fileRaw files an article offered as id from a peer.
func (s *transferSite) fileRaw(id, raw string) (counters.TransferDisposition, error) {
	s.t.Helper()
	transfer := admission.Transfer{Peer: "upstream", Identities: []string{"upstream.example"}, PathIdentity: "news.example"}
	return s.service.File(s.t.Context(), transfer, id, []byte(raw))
}

func (s *transferSite) date(name string, ahead time.Duration) string {
	return name + ": " + s.now.Add(ahead).Format(time.RFC1123Z) + "\r\n"
}

type discardDelivery struct{}

func (discardDelivery) Enqueue(string, article.Parsed, spool.Token, time.Time) {}
func (discardDelivery) ExpireQueues(time.Time) (int, error)                    { return 0, nil }

// RFC 5537 section 3.6 step 2: a relaying agent rejects an article whose
// Injection-Date, or Date without it, is more than 24 hours after its
// arrival. Exactly 24 hours ahead is accepted; the refusal counts as
// rejected and is logged at DEBUG with the Message-ID.
func TestFileRejectsArticlesDatedMoreThanADayAhead(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	s := newTransferSite(t)
	day := 24 * time.Hour
	for _, c := range []struct {
		id, dates string
		want      counters.TransferDisposition
	}{
		{"<date-24h@example.net>", s.date("Date", day), counters.TransferAccepted},
		{"<date-24h1s@example.net>", s.date("Date", day+time.Second), counters.TransferRejected},
		{"<injection-24h@example.net>", s.date("Date", 0) + s.date("Injection-Date", day), counters.TransferAccepted},
		{"<injection-24h1s@example.net>", s.date("Date", 0) + s.date("Injection-Date", day+time.Second), counters.TransferRejected},
		// Injection-Date decides over Date, both ways.
		{"<injection-decides-past@example.net>", s.date("Date", 2*day) + s.date("Injection-Date", 0), counters.TransferAccepted},
		{"<injection-decides-future@example.net>", s.date("Date", 0) + s.date("Injection-Date", 2*day), counters.TransferRejected},
	} {
		got, err := s.file(c.id, c.dates)
		if got != c.want {
			t.Errorf("%s: %v (%v), want %v", c.id, got, err, c.want)
		}
		if known, article := articlestest.Lookup(t, s.history, c.id); !known || (article != nil) != (c.want == counters.TransferAccepted) {
			t.Errorf("%s: known %v, article %+v; want history, and a body only if accepted", c.id, known, article)
		}
		if c.want == counters.TransferRejected {
			if err == nil || !strings.Contains(err.Error(), "24 hours in the future") {
				t.Errorf("%s: error %v, want the future date named", c.id, err)
			}
			if !strings.Contains(buf.String(), "message-id="+c.id) {
				t.Errorf("%s not logged:\n%s", c.id, buf.String())
			}
		}
	}
	snapshot := s.service.Counters()
	if snapshot.Accepted != 3 || snapshot.Rejected != 3 {
		t.Fatalf("accepted %d, rejected %d, want 3 and 3", snapshot.Accepted, snapshot.Rejected)
	}
	if !strings.Contains(buf.String(), "level=DEBUG") {
		t.Fatalf("not logged at DEBUG:\n%s", buf.String())
	}
}
