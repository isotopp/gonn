package storage

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gonn/internal/metadata"

	"gonn/internal/spool"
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
// retired member, a cycbuff in a metabuf of its own name, an empty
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
		article := metadata.Article{
			History: metadata.History{
				MessageID: id,
				PostedAt:  time.Date(2026, time.November, 29, 12, 34, 56, 0, time.UTC).Add(day),
				ArrivedAt: time.Date(2026, time.November, 29, 12, 35, 10, 91234, time.UTC).Add(day),
			},
			Body: &metadata.BodyMetadata{Token: token, Newsgroups: []string{"local.test"}, FiledGroups: []string{"local.test"}},
		}
		if err := site.history.File(t.Context(), article, ""); err != nil {
			t.Fatal(err)
		}
	}
	return manager
}

func TestStatsTextMatchesTheGoldenCopy(t *testing.T) {
	local := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = local })
	manager := goldenStatsManager(t)
	golden(t, "stats-pending.txt", manager.StatsText(t.Context()))
	if err := manager.countReferences(t.Context()); err != nil {
		t.Fatal(err)
	}
	golden(t, "stats-counted.txt", manager.StatsText(t.Context()))
}
