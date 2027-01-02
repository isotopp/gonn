package storage

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/spool"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

// golden compares got with the file testdata/name, or rewrites the file
// with -update. The files were written by the code before the stats
// command carried structured data, so they pin its text output.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("text differs from %s:\ngot:\n%s\nwant:\n%s", path, got, want)
	}
}

// goldenStatsManager opens a site with a metabuf of an active and a
// retired member, a buffer in a metabuf of its own name, an empty
// metabuf, and one stored article.
func goldenStatsManager(t *testing.T) *Manager {
	t.Helper()
	site := newTestSite(t)
	for _, name := range []string{"extra", "loose"} {
		if err := spool.Create(filepath.Join(site.storage, name+".cycbuff"), 64<<10); err != nil {
			t.Fatal(err)
		}
	}
	site.write("storage.yaml", `buffers:
  - name: default
    size: 64KiB
  - name: extra
    size: 64KiB
    retired: true
    auto-remove: true
  - name: loose
    size: 64KiB
metabufs:
  - name: default
    members: [default, extra]
  - name: idle
    members: []
rules:
  - name: default
    groups: "*"
    to: default
`)
	manager := site.open()
	for i, id := range []string{"<first@example.net>", "<second@example.net>"} {
		raw := []byte("Message-ID: " + id + "\r\n\r\nbody\r\n")
		token, release, err := manager.Store(t.Context(), manager.Active(), "default", raw, spool.Token{})
		if err != nil {
			t.Fatal(err)
		}
		release()
		day := time.Duration(i) * 24 * time.Hour
		article := articles.Article{
			History: articles.History{
				MessageID: id,
				PostedAt:  time.Date(2026, time.November, 29, 12, 34, 56, 0, time.UTC).Add(day),
				ArrivedAt: time.Date(2026, time.November, 29, 12, 35, 10, 91234, time.UTC).Add(day),
			},
			Body: &articles.BodyMetadata{Token: token, Newsgroups: []string{"local.test"}, FiledGroups: []string{"local.test"}},
		}
		if err := site.history.Record(t.Context(), article, nil); err != nil {
			t.Fatal(err)
		}
	}
	return manager
}

// roundTrip passes stats through JSON, as the control reply carries them
// from the daemon to the client.
func roundTrip(t *testing.T, stats Stats) Stats {
	t.Helper()
	data, err := json.Marshal(stats)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Stats
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	return decoded
}

func TestStatsTextMatchesTheGoldenCopy(t *testing.T) {
	local := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = local })
	manager := goldenStatsManager(t)
	golden(t, "stats-pending.txt", roundTrip(t, manager.Stats(t.Context())).Text())
	if _, _, counted := manager.CountedArticles(); counted {
		t.Error("the articles are counted before the first count")
	}
	if err := manager.countReferences(t.Context()); err != nil {
		t.Fatal(err)
	}
	golden(t, "stats-counted.txt", roundTrip(t, manager.Stats(t.Context())).Text())
	if count, last, counted := manager.CountedArticles(); count != 2 || last != 2 || !counted {
		t.Errorf("%d articles are counted at the history ID %d, %v; want 2 at 2", count, last, counted)
	}
}

// A figure that could not be read prints as unknown with its error, as
// before the stats carried structured data.
func TestStatsTextReportsErrors(t *testing.T) {
	ready := false
	stats := Stats{
		Metabufs: []MetabufStats{
			{Name: "broken", Members: []string{"spool"}, OldestError: "read failed", CurrentMemberError: "no turn", HorizonError: "locked"},
			{Name: "late", Members: []string{}, Horizon: new(int64(7)), HorizonArrivedError: "busy"},
		},
		Buffers: []BufferStats{{
			Name: "spool", Metabuf: "broken", State: "active", CapacityBytes: 100, UsedBytes: 1, DataBytes: 3,
			NewestError: "closed", ReadyForRemoval: &ready, Current: true,
		}, {
			Name: "loose", State: "retired", CapacityBytes: 100, DataBytes: 3, ReadyForRemovalError: "count failed",
		}},
	}
	want := `storage metabuf broken members: spool
storage metabuf broken articles: pending
storage metabuf broken oldest arrived: unknown (read failed)
storage metabuf broken oldest posted: unknown (read failed)
storage metabuf broken newest arrived: none
storage metabuf broken newest posted: none
storage metabuf broken current member: unknown (no turn)
storage metabuf broken horizon: unknown (locked)
storage metabuf broken horizon arrived: unknown (locked)
storage spool state: active
storage spool capacity bytes: 100
storage spool fill: 33.3%
storage spool articles: pending
storage spool oldest arrived: none
storage spool oldest posted: none
storage spool newest arrived: unknown (closed)
storage spool newest posted: unknown (closed)
storage spool current: yes
storage spool auto-remove: no
storage spool ready for removal: no
storage metabuf late members: 
storage metabuf late articles: pending
storage metabuf late oldest arrived: none
storage metabuf late oldest posted: none
storage metabuf late newest arrived: none
storage metabuf late newest posted: none
storage metabuf late current member: none
storage metabuf late horizon: 7
storage metabuf late horizon arrived: unknown (busy)
storage loose state: retired
storage loose capacity bytes: 100
storage loose fill: 0.0%
storage loose articles: pending
storage loose oldest arrived: none
storage loose oldest posted: none
storage loose newest arrived: none
storage loose newest posted: none
storage loose current: no
storage loose auto-remove: no
storage loose ready for removal: unknown (count failed)
`
	if got := roundTrip(t, stats).Text(); got != want {
		t.Errorf("text:\n%s\nwant:\n%s", got, want)
	}
}
