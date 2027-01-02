package storage

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/groups"
)

const (
	notLoaded  = "storage.yaml has changes that are not loaded yet; run gonn reload, or undo them"
	editedRule = "rules:\n  - name: edited\n    groups: local.*\n    to: trash\n"
)

// edit adds a rule to storage.yaml by hand.
func (s *testSite) edit() {
	s.t.Helper()
	data, err := os.ReadFile(filepath.Join(s.dir, rulesFilename))
	if err != nil {
		s.t.Fatal(err)
	}
	s.write(rulesFilename, strings.Replace(string(data), "rules:\n", editedRule, 1))
}

func (s *testSite) reload(m *Manager) {
	s.t.Helper()
	reload, err := m.PrepareReload()
	if err != nil {
		s.t.Fatal(err)
	}
	reload.Commit()
}

// newRingSite has the metabuf default with the buffers default, second and
// third, and a storage.yaml that gonn wrote.
func newRingSite(t *testing.T) (*testSite, *Manager) {
	t.Helper()
	site := newTestSite(t)
	manager := site.open()
	for _, err := range []error{
		second(manager.AddBuffer([]string{"second", "64KiB", "default"})),
		second(manager.AddBuffer([]string{"third", "64KiB", "default"})),
		manager.Sync(t.Context(), "", enoughRoom),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return site, manager
}

// No command overwrites an edit of storage.yaml that is not loaded, or stages a
// proposal without it.
func TestStorageCommandsKeepEditsThatAreNotLoaded(t *testing.T) {
	site, manager := newRingSite(t)
	commands := []struct {
		name string
		run  func() error
	}{
		{"buffer add", func() error { return second(manager.AddBuffer([]string{"added", "64KiB"})) }},
		{"metabuf add", func() error { return second(manager.AddMetabuf([]string{"empty"})) }},
		{"rule set", func() error { return second(manager.SetRule([]string{"set", "alt.*", "trash", ""})) }},
		{"sync", func() error { return manager.Sync(t.Context(), "", enoughRoom) }},
		{"junk enable", func() error { return second(manager.MakeOwnBuffer(t.Context(), groups.Junk, 0, 64<<10, enoughRoom)) }},
		{"retire", func() error { return second(manager.RetireBuffer(t.Context(), []string{"second"})) }},
		{"remove", func() error { return second(manager.RemoveBuffer(t.Context(), []string{"second"})) }},
	}
	refused := func(when string, skip string) {
		t.Helper()
		files := site.files()
		for _, command := range commands {
			if command.name == skip {
				continue
			}
			if err := command.run(); err == nil || !strings.Contains(err.Error(), notLoaded) {
				t.Errorf("%s %s: %v", command.name, when, err)
			}
			if got := site.files(); got != files {
				t.Fatalf("%s %s changed\n%s\nto\n%s", command.name, when, files, got)
			}
		}
	}
	site.edit()
	refused("with an edit", "remove") // The buffer is not retired yet.
	site.reload(manager)
	for _, command := range commands {
		if err := command.run(); err != nil {
			t.Errorf("%s after a reload: %v", command.name, err)
		}
		if rules := site.read(rulesFilename).Rules; ruleIndex(rules, "edited") < 0 {
			t.Fatalf("%s lost the edit: %+v", command.name, rules)
		}
	}
}

// An edit while a sync allocates its buffers stops the sync.
func TestAnEditDuringASyncIsKept(t *testing.T) {
	site, manager := newRingSite(t)
	if _, err := manager.AddBuffer([]string{"added", "64KiB"}); err != nil {
		t.Fatal(err)
	}
	err := manager.change(t.Context(), func() (next, draft Configuration, err error) {
		draft, err = manager.editDraft()
		site.edit()
		return draft, draft, err
	})
	if err == nil || !strings.Contains(err.Error(), notLoaded) {
		t.Errorf("sync = %v", err)
	}
	if files := site.files(); strings.Contains(files, "added.cycbuff") || !strings.Contains(files, "name: edited") {
		t.Errorf("after the sync:\n%s", files)
	}
}

// Who undoes an edit runs no reload. The next edit is another one, so the log says again
// that a removal waits for it.
func TestAnUndoneEditIsForgotten(t *testing.T) {
	site, manager := newRingSite(t)
	for _, name := range []string{"second", "third"} {
		if _, err := manager.RetireBuffer(t.Context(), []string{name}); err != nil {
			t.Fatal(err)
		}
	}
	if err := manager.markAutoRemove("second"); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(previous)
	path := filepath.Join(site.dir, rulesFilename)
	loaded, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	site.edit()
	manager.RemoveMarkedBuffers(t.Context())
	if err := os.WriteFile(path, loaded, 0o600); err != nil {
		t.Fatal(err)
	}
	if removed := manager.RemoveMarkedBuffers(t.Context()); len(removed) != 1 {
		t.Fatalf("removed %q after the undo", removed)
	}
	if err := manager.markAutoRemove("third"); err != nil {
		t.Fatal(err)
	}
	site.edit()
	manager.RemoveMarkedBuffers(t.Context())
	if lines := strings.Count(log.String(), notLoaded); lines != 2 {
		t.Errorf("%d lines about two edits:\n%s", lines, log.String())
	}
}

// gonn removes a marked buffer by itself. While storage.yaml has an edit that is
// not loaded, the buffer stays, and goes after the reload.
func TestAutomaticRemovalWaitsForTheReload(t *testing.T) {
	site, manager := newRingSite(t)
	if _, err := manager.RetireBuffer(t.Context(), []string{"second"}); err != nil {
		t.Fatal(err)
	}
	if err := manager.markAutoRemove("second"); err != nil {
		t.Fatal(err)
	}
	site.edit()
	files := site.files()
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(previous)
	for range 2 { // It tries every ten seconds, but says so once.
		if removed := manager.RemoveMarkedBuffers(t.Context()); len(removed) != 0 || site.files() != files {
			t.Errorf("removed %q:\n%s", removed, site.files())
		}
	}
	if lines := strings.Count(log.String(), notLoaded); lines != 1 {
		t.Errorf("%d lines about it:\n%s", lines, log.String())
	}
	if _, err := manager.RemoveBuffer(t.Context(), []string{"second"}); err == nil || !strings.Contains(err.Error(), notLoaded) {
		t.Errorf("remove = %v", err)
	}
	site.reload(manager)
	if removed := manager.RemoveMarkedBuffers(t.Context()); len(removed) != 1 {
		t.Errorf("removed %q after the reload", removed)
	}
	if rules := site.read(rulesFilename).Rules; ruleIndex(rules, "edited") < 0 {
		t.Errorf("the edit is gone: %+v", rules)
	}
}
