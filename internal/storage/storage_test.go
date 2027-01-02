package storage

import (
	"bytes"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/spool"
)

// testSite is a site directory with a storage directory holding a 64 KiB
// default cycbuff and the article store, as a new site has after init.
type testSite struct {
	t       *testing.T
	dir     string
	storage string
	history *articles.Store
}

func newTestSite(t *testing.T) *testSite {
	t.Helper()
	dir := t.TempDir()
	site := &testSite{t: t, dir: dir, storage: filepath.Join(dir, "storage")}
	if err := os.Mkdir(site.storage, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := spool.Create(filepath.Join(site.storage, "default.cycbuff"), 64<<10); err != nil {
		t.Fatal(err)
	}
	site.history = articlestest.Open(t, site.storage, articles.Options{})
	return site
}

func (s *testSite) open() *Manager {
	s.t.Helper()
	manager, err := Open(s.dir, s.storage, spool.Options{}, s.history)
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { _ = manager.Close() })
	return manager
}

func (s *testSite) write(name, content string) {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.dir, name), []byte(content), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

func (s *testSite) read(name string) Configuration {
	s.t.Helper()
	cfg, err := ReadConfiguration(filepath.Join(s.dir, name))
	if err != nil {
		s.t.Fatal(err)
	}
	return cfg
}

func TestOpenWithoutStorageFileServesTheDefaultBuffer(t *testing.T) {
	active := newTestSite(t).open().Active()
	want := Configuration{
		Buffers:  []BufferSettings{{Name: "default", Size: "64 KiB"}},
		Metabufs: []MetabufSettings{{Name: "default", Members: []string{"default"}}},
		Rules:    []RuleSettings{{Name: "default", Groups: "*", Destination: "default"}},
	}
	if !equalConfigurations(active.Config, want) {
		t.Fatalf("active configuration = %+v; want %+v", active.Config, want)
	}
	if len(active.Rules) != 1 || active.Rules[0].Destination != "default" {
		t.Fatalf("compiled rules = %+v", active.Rules)
	}
	if buffer := active.Buffers["default"]; buffer == nil || buffer.retired || buffer.Size() != 64<<10 {
		t.Fatalf("default buffer = %+v", buffer)
	}
}

func TestOpenRefusesABufferOfTheWrongSize(t *testing.T) {
	site := newTestSite(t)
	site.write("storage.yaml", "buffers:\n  - name: default\n    size: 128KiB\nrules:\n  - name: default\n    groups: \"*\"\n    to: default\n")
	_, err := Open(site.dir, site.storage, spool.Options{}, site.history)
	if err == nil || !strings.Contains(err.Error(), "has size 64 KiB, expected 128 KiB") {
		t.Fatalf("Open = %v; want a size mismatch", err)
	}
}

func TestReadConfigurationRefusesUnknownKeysAndSecondDocuments(t *testing.T) {
	site := newTestSite(t)
	for name, content := range map[string]string{
		"unknown key":     "buffers: []\nsurprise: true\n",
		"second document": "buffers: []\n---\nbuffers: []\n",
	} {
		site.write("storage.yaml", content)
		if _, err := ReadConfiguration(filepath.Join(site.dir, "storage.yaml")); err == nil || !strings.Contains(err.Error(), "storage.yaml") {
			t.Errorf("%s: ReadConfiguration = %v; want an error naming storage.yaml", name, err)
		}
	}
	if _, err := ReadConfiguration(filepath.Join(site.dir, "missing.yaml")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing file: ReadConfiguration = %v; want fs.ErrNotExist", err)
	}
}

func TestIndexesFindSettingsByName(t *testing.T) {
	cfg := Configuration{
		Buffers:  []BufferSettings{{Name: "one"}, {Name: "two"}},
		Metabufs: []MetabufSettings{{Name: "ring"}, {Name: "spare"}},
	}
	if bufferIndex(cfg.Buffers, "two") != 1 || bufferIndex(cfg.Buffers, "three") != -1 {
		t.Error("bufferIndex does not find cycbuffs by name")
	}
	if MetabufIndex(cfg.Metabufs, "spare") != 1 || MetabufIndex(cfg.Metabufs, "two") != -1 {
		t.Error("MetabufIndex does not find metabufs by name")
	}
}

func TestStoreAppendsToTheCurrentMember(t *testing.T) {
	manager := newTestSite(t).open()
	raw := []byte("Message-ID: <stored@example.net>\r\n\r\nbody\r\n")
	token, release, err := manager.Store(t.Context(), manager.Active(), "default", raw, spool.Token{})
	if err != nil {
		t.Fatal(err)
	}
	release()
	buffer := manager.Active().Buffers["default"]
	if token.BufferID != buffer.ID() {
		t.Fatalf("token names buffer %x; want the default buffer", token.BufferID)
	}
	stored, err := buffer.Read(token)
	if err != nil || !bytes.Equal(stored, raw) {
		t.Fatalf("Read = %q, %v; want the stored article", stored, err)
	}
	if _, _, err := manager.Store(t.Context(), manager.Active(), "missing", raw, spool.Token{}); !errors.Is(err, errMetabufUnavailable) {
		t.Fatalf("Store to an unknown metabuf = %v; want it unavailable", err)
	}
}

func TestSyncActivatesStagedChanges(t *testing.T) {
	site := newTestSite(t)
	manager := site.open()
	if out, err := manager.AddBuffer([]string{"extra", "64KiB", "default"}); err != nil || out != "extra\t64 KiB\tmember of metabuf default\tawaiting sync\n" {
		t.Fatalf("AddBuffer = %q, %v", out, err)
	}
	if out, err := manager.AddMetabuf([]string{"spare"}); err != nil || out != "spare\tawaiting sync\n" {
		t.Fatalf("AddMetabuf = %q, %v", out, err)
	}
	if out, err := manager.SetRule([]string{"local", "local.*", "default", ""}); err != nil || out != "local\tawaiting sync\n" {
		t.Fatalf("SetRule = %q, %v", out, err)
	}
	want := "active\ndefault\t*\tdefault\nproposed (awaiting sync)\nlocal\tlocal.*\tdefault\ndefault\t*\tdefault\n"
	if list, err := manager.ListRules(); err != nil || list.Text() != want {
		t.Fatalf("ListRules = %q, %v; want %q", list.Text(), err, want)
	}
	if manager.Active().Buffers["extra"] != nil {
		t.Fatal("a staged cycbuff is active before sync")
	}

	if err := manager.Sync(t.Context(), "", enoughRoom); err != nil {
		t.Fatal(err)
	}
	active := manager.Active()
	if active.Buffers["extra"] == nil || len(active.Rules) != 2 {
		t.Fatalf("after sync: buffers %v, %d rules", slices.Sorted(maps.Keys(active.Buffers)), len(active.Rules))
	}
	if cfg := site.read("storage.yaml"); !equalConfigurations(cfg, active.Config) {
		t.Fatalf("storage.yaml = %+v; want the active configuration %+v", cfg, active.Config)
	}
	if _, err := os.Stat(filepath.Join(site.dir, "storage-proposed.yaml")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the proposal remains after sync: %v", err)
	}
	if _, err := os.Stat(filepath.Join(site.storage, "extra.cycbuff")); err != nil {
		t.Fatal(err)
	}

	// Removals are staged and synced the same way.
	if _, err := manager.RemoveRule([]string{"local"}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.RemoveMetabuf([]string{"spare"}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.RemoveMetabuf([]string{"default"}); err == nil || !strings.Contains(err.Error(), "still has members") {
		t.Fatalf("RemoveMetabuf of a metabuf with members = %v", err)
	}
	if err := manager.Sync(t.Context(), "", enoughRoom); err != nil {
		t.Fatal(err)
	}
	if cfg := manager.Active().Config; len(cfg.Rules) != 1 || MetabufIndex(cfg.Metabufs, "spare") >= 0 {
		t.Fatalf("after the second sync: %+v", cfg)
	}
}

func TestReloadPublishesRulesAndRefusesBufferChanges(t *testing.T) {
	site := newTestSite(t)
	manager := site.open()
	site.write("storage.yaml", "buffers:\n  - name: default\n    size: 64KiB\nrules:\n  - name: junk\n    groups: junk.*\n    to: trash\n  - name: default\n    groups: \"*\"\n    to: default\n")
	reload, err := manager.PrepareReload()
	if err != nil {
		t.Fatal(err)
	}
	reload.Commit()
	reload.Discard() // Does nothing after Commit.
	if rules := manager.Active().Rules; len(rules) != 2 || rules[0].Destination != "trash" {
		t.Fatalf("rules after reload = %+v", rules)
	}

	for name, content := range map[string]string{
		"resized buffer":  "buffers:\n  - name: default\n    size: 128KiB\nrules:\n  - name: default\n    groups: \"*\"\n    to: default\n",
		"changed metabuf": "buffers:\n  - name: default\n    size: 64KiB\nmetabufs:\n  - name: ring\n    members: [default]\nrules:\n  - name: default\n    groups: \"*\"\n    to: ring\n",
	} {
		site.write("storage.yaml", content)
		if _, err := manager.PrepareReload(); err == nil {
			t.Errorf("%s: PrepareReload succeeded", name)
		}
	}
	// A refused or discarded reload releases the lock and keeps storage.
	site.write("storage.yaml", "buffers:\n  - name: default\n    size: 64KiB\nrules:\n  - name: default\n    groups: \"*\"\n    to: default\n")
	reload, err = manager.PrepareReload()
	if err != nil {
		t.Fatal(err)
	}
	reload.Discard()
	if rules := manager.Active().Rules; len(rules) != 2 {
		t.Fatalf("a discarded reload changed the rules: %+v", rules)
	}
}

func TestRetireAutoRemoveAndDeleteBuffer(t *testing.T) {
	site := newTestSite(t)
	manager := site.open()
	if _, err := manager.AddBuffer([]string{"extra", "64KiB", "default"}); err != nil {
		t.Fatal(err)
	}
	if err := manager.Sync(t.Context(), "", enoughRoom); err != nil {
		t.Fatal(err)
	}

	manager.mu.Lock()
	defer manager.mu.Unlock()
	if manager.syncing {
		t.Fatal("a sync is reported after it finished")
	}
	if _, err := manager.findBuffer([]string{"missing"}); err == nil {
		t.Fatal("findBuffer found an unknown cycbuff")
	}
	extra, err := manager.findBuffer([]string{"extra"})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.retire(t.Context(), "extra", extra); err != nil {
		t.Fatal(err)
	}
	if !extra.retired {
		t.Fatal("retired cycbuff still takes writes")
	}
	if err := manager.retire(t.Context(), "extra", extra); err == nil || !strings.Contains(err.Error(), "already retired") {
		t.Fatalf("second retire = %v", err)
	}
	defaultBuffer, err := manager.findBuffer([]string{"default"})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.retire(t.Context(), "default", defaultBuffer); err == nil || !strings.Contains(err.Error(), "redirect active storage rule") {
		t.Fatalf("retiring the last active member = %v", err)
	}
	if err := manager.markAutoRemove("extra"); err != nil {
		t.Fatal(err)
	}
	cfg := site.read("storage.yaml")
	if index := bufferIndex(cfg.Buffers, "extra"); index < 0 || !cfg.Buffers[index].Retired || !cfg.Buffers[index].AutoRemove {
		t.Fatalf("storage.yaml after retire and auto-remove = %+v", cfg.Buffers)
	}

	err = manager.deleteBuffer("extra", extra)
	if err != nil {
		t.Fatal(err)
	}
	if manager.Active().Buffers["extra"] != nil || bufferIndex(manager.Active().Config.Buffers, "extra") >= 0 {
		t.Fatal("deleted cycbuff is still active")
	}
	if cfg := site.read("storage.yaml"); bufferIndex(cfg.Buffers, "extra") >= 0 || !slices.Equal(cfg.Metabufs[0].Members, []string{"default"}) {
		t.Fatalf("storage.yaml after delete = %+v", cfg)
	}
	entries, err := os.ReadDir(site.storage)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), "extra") {
			t.Errorf("deleted cycbuff left %s", entry.Name())
		}
	}
}

func TestWrapSweeperPassWithoutOverwritesClearsNothing(t *testing.T) {
	manager := newTestSite(t).open()
	if _, release, err := manager.Store(t.Context(), manager.Active(), "default", []byte("article\r\n"), spool.Token{}); err != nil {
		t.Fatal(err)
	} else {
		release()
	}
	if cleared, err := manager.NewWrapSweeper().pass(t.Context()); err != nil || cleared != 0 {
		t.Fatalf("pass = %d, %v; want nothing cleared", cleared, err)
	}
}

func TestWrapSweepSkipsWhileExpiryRuns(t *testing.T) {
	manager := newTestSite(t).open()
	if _, err := manager.AddBuffer([]string{"extra", "64KiB", "default"}); err != nil {
		t.Fatal(err)
	}
	if err := manager.Sync(t.Context(), "", enoughRoom); err != nil {
		t.Fatal(err)
	}
	if out, err := manager.RetireBuffer(t.Context(), []string{"extra"}); err != nil || out != "retired buffer extra\n" {
		t.Fatalf("RetireBuffer = %q, %v", out, err)
	}
	// Mark the empty cycbuff without removing it, as if its last
	// reference had just been cleared.
	manager.mu.Lock()
	err := manager.markAutoRemove("extra")
	manager.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}

	sweeper := manager.NewWrapSweeper()
	end := manager.BeginExpiry()
	if cleared, err := sweeper.Run(t.Context()); err != nil || cleared != 0 {
		t.Fatalf("Run during expiry = %d, %v", cleared, err)
	}
	if manager.Active().Buffers["extra"] == nil {
		t.Fatal("a sweep during expiry removed a marked cycbuff")
	}
	end()
	if _, err := sweeper.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if manager.Active().Buffers["extra"] != nil {
		t.Fatal("a sweep after expiry kept a marked cycbuff that is ready for removal")
	}
}

func TestFixedServesGivenBuffers(t *testing.T) {
	dir := t.TempDir()
	open := func(name string) *spool.Buffer {
		path := filepath.Join(dir, name+".cycbuff")
		if err := spool.Create(path, 64<<10); err != nil {
			t.Fatal(err)
		}
		buffer, err := spool.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = buffer.Close() })
		return buffer
	}
	cfg := Configuration{Buffers: []BufferSettings{{Name: "old", Retired: true}, {Name: "new"}}}
	active := Fixed(cfg, map[string]*spool.Buffer{"old": open("old"), "new": open("new")}, nil).Active()
	if !active.Buffers["old"].retired || active.Buffers["new"].retired {
		t.Fatal("Fixed does not take retirement from the configuration")
	}
	if !equalConfigurations(active.Config, cfg) {
		t.Fatalf("Fixed configuration = %+v", active.Config)
	}
}
