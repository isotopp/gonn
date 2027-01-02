package tests

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
)

// gonn finds damage in the article store before readers do (US-08 of the
// article-store epic). A damaged store stops the start, and no file of it
// changes, so that the operator can still look at it and restore it. What
// damage can be found is tested in internal/pebblefs.

// articleID is an article of newArticleSite.
func articleID(n int) string { return fmt.Sprintf("<stored-%04d@example.net>", n) }

// newArticleSite returns a site that was stopped after a sync round, and the
// directory of its article store. The store has a table with the first half of
// the articles and a log with the rest.
func newArticleSite(t *testing.T) (binary, site, dir string) {
	t.Helper()
	binary, site = buildControlTestBinary(t), shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	startControlTestDaemon(t, binary, site)()
	const half = 2000
	for start := 0; start < 2*half; start += half {
		db := openArticles(t, site)
		// Many at a time share a batch. One by one, each would wait for its own.
		var filing sync.WaitGroup
		const filers = 100
		for filer := range filers {
			filing.Go(func() {
				for n := start + filer; n < start+half; n += filers {
					history := articles.History{MessageID: articleID(n), PostedAt: time.Now(), ArrivedAt: time.Now()}
					if err := db.Record(t.Context(), articles.Article{History: history}, nil); err != nil {
						t.Error(err)
						return
					}
				}
			})
		}
		filing.Wait()
		if err := db.Sync(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return binary, site, filepath.Join(site, "storage", articles.Dirname)
}

// articleFiles returns the files of the article store with their checksums.
func articleFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name()] = fmt.Sprintf("%d %x", len(data), sha256.Sum256(data))
	}
	return files
}

// largest returns the path of the largest file that matches the pattern.
func largest(t *testing.T, dir, pattern string) string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no file %s in %s: %v", pattern, dir, err)
	}
	return slices.MaxFunc(paths, func(a, b string) int { return int(fileSize(t, a) - fileSize(t, b)) })
}

func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

// damageMiddle overwrites the middle half of a file.
func damageMiddle(t *testing.T, path string) {
	t.Helper()
	size := fileSize(t, path)
	overwrite(t, path, size/4, []byte(strings.Repeat("damage! ", int(size/16))))
}

func TestDamagedArticleStoreStopsTheStart(t *testing.T) {
	t.Parallel()
	binary, site, dir := newArticleSite(t)
	for _, c := range []struct {
		name, file string
		damage     func(t *testing.T, path string)
		// unchecked is set if the start is refused without the check too.
		unchecked bool
	}{
		{"table", "*.sst", damageMiddle, false},
		{"log", "*.log", damageMiddle, true},
		{"manifest", "MANIFEST-*", damageMiddle, true},
		{"manifest missing", "MANIFEST-*", func(t *testing.T, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}, true},
	} {
		path := largest(t, dir, c.file)
		sound, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		c.damage(t, path)
		before := articleFiles(t, dir)
		for _, check := range []string{"true", "false"} {
			if check == "false" && !c.unchecked {
				continue // See TestDamageFoundByAReader.
			}
			t.Run(c.name+", check "+check, func(t *testing.T) {
				setDaemonEnv(t, "GONN_METADATA_CHECK_AT_START", check)
				output := serveFails(t, binary, site)
				for _, want := range []string{dir, "damaged", filepath.Base(path)} {
					if !strings.Contains(output, want) {
						t.Errorf("the message lacks %q:\n%s", want, output)
					}
				}
				if after := articleFiles(t, dir); !maps.Equal(after, before) {
					t.Errorf("the refused start changed the store:\nbefore %v\nafter  %v", before, after)
				}
			})
		}
		if err := os.WriteFile(path, sound, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// With its files restored the store is whole again.
	startControlTestDaemon(t, binary, site)()
	db := openArticles(t, site)
	for _, n := range []int{0, 3999} {
		if known, err := db.Known(t.Context(), articleID(n)); err != nil || !known {
			t.Errorf("%s: known %v, %v", articleID(n), known, err)
		}
	}
}

// Without the check at the start, gonn starts on a damaged table. A reader or
// an offer then meets the damage, and the next sync round makes the admission
// state failed, though nothing is filed.
func TestDamageFoundByAReader(t *testing.T) {
	t.Parallel()
	binary, site, dir := newArticleSite(t)
	// This start writes the log to a table and compacts. The next one then has
	// no reason to, and does not meet the damage itself.
	startControlTestDaemon(t, binary, site)()
	damageMiddle(t, largest(t, dir, "*.sst"))
	setDaemonEnv(t, "GONN_METADATA_CHECK_AT_START", "false")
	setDaemonEnv(t, "GONN_SYNC_INTERVAL", "50ms")
	defer startControlTestDaemon(t, binary, site)()
	configureIHAVEPeer(t, binary, site)
	if line := admissionLine(t, binary, site); !strings.HasPrefix(line, "admission: running") {
		t.Fatalf("before anything reads the damage %s", line)
	}
	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()
	for n := range 20 { // All of them are known. Half of them are in the damage.
		if _, err := fmt.Fprintf(conn, "IHAVE %s\r\n", articleID(n)); err != nil {
			t.Fatal(err)
		}
		reply, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(reply, "335") {
			t.Fatalf("gonn asks for %s, which it has: %s", articleID(n), reply)
		}
	}
	waitUntil(t, "the failed state", func() (bool, any) {
		line := admissionLine(t, binary, site)
		return strings.Contains(line, "failed") && strings.Contains(line, "article"), line
	})
}

// gonn storage check reads both stores of a running site.
func TestStorageCheckOfTheArticleStore(t *testing.T) {
	t.Parallel()
	binary, site, dir := newArticleSite(t)
	setDaemonEnv(t, "GONN_METADATA_CHECK_AT_START", "false")
	stop := startControlTestDaemon(t, binary, site)
	output := controlTestCommand(t, binary, site, true, "storage", "check")
	for _, want := range []string{"metadata database ok, checked in ", "article store ok, checked in "} {
		if !strings.Contains(output, want) {
			t.Errorf("storage check lacks %q:\n%s", want, output)
		}
	}
	stop()

	table := largest(t, dir, "*.sst")
	damageMiddle(t, table)
	defer startControlTestDaemon(t, binary, site)()
	output = controlTestCommand(t, binary, site, false, "storage", "check")
	for _, want := range []string{
		"metadata database ok, checked in ", dir, "damaged", filepath.Base(table), "admission stopped until a restart",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("storage check of a damaged table lacks %q:\n%s", want, output)
		}
	}
	if line := admissionLine(t, binary, site); !strings.Contains(line, "failed") || !strings.Contains(line, "article") {
		t.Errorf("after a failed check %s; want the article store failed", line)
	}
}

func TestArticleStoreInUseStopsTheStart(t *testing.T) {
	t.Parallel()
	binary, site, dir := newArticleSite(t)
	db := openArticles(t, site) // This process has it now.
	for _, check := range []string{"true", "false"} {
		setDaemonEnv(t, "GONN_METADATA_CHECK_AT_START", check)
		output := serveFails(t, binary, site)
		for _, want := range []string{dir, "in use by another process"} {
			if !strings.Contains(output, want) {
				t.Errorf("check %s: the message lacks %q:\n%s", check, want, output)
			}
		}
	}
	if known, err := db.Known(t.Context(), articleID(1)); err != nil || !known {
		t.Errorf("after the refused starts %s: known %v, %v", articleID(1), known, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	startControlTestDaemon(t, binary, site)()
}

func TestSiteWithoutAnArticleStoreGetsAnEmptyOne(t *testing.T) {
	t.Parallel()
	binary, site, dir := newArticleSite(t)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	stop := startControlTestDaemon(t, binary, site)
	if _, err := os.Stat(dir); err != nil {
		t.Error(err)
	}
	if output := controlTestCommand(t, binary, site, true, "storage", "check"); !strings.Contains(output, "article store ok") {
		t.Errorf("storage check of an empty store:\n%s", output)
	}
	stop()
	db := openArticles(t, site)
	if known, err := db.Known(t.Context(), articleID(1)); err != nil || known {
		t.Errorf("the new store knows %s: %v, %v", articleID(1), known, err)
	}
}
