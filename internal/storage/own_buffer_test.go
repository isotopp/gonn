package storage

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/spool"
)

func enoughRoom(int64) error { return nil }

// files returns the names in the storage directory and the two storage documents.
func (s *testSite) files() string {
	s.t.Helper()
	var all []string
	entries, err := os.ReadDir(s.storage)
	if err != nil {
		s.t.Fatal(err)
	}
	for _, entry := range entries {
		all = append(all, entry.Name())
	}
	for _, name := range []string{rulesFilename, draftFilename} {
		data, err := os.ReadFile(filepath.Join(s.dir, name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			s.t.Fatal(err)
		}
		all = append(all, name+": "+string(data))
	}
	return strings.Join(all, "\n")
}

func TestJunkBufferIsMadeAtOnceAndUndone(t *testing.T) {
	site := newTestSite(t)
	manager := site.open()
	if need, err := manager.CheckOwnBuffer(groups.Junk, 0, 128<<10, enoughRoom); err != nil || need != 128<<10 {
		t.Fatalf("CheckOwnBuffer = %d, %v; want 128 KiB", need, err)
	}
	if manager.Active().NoPlaceFor(groups.Junk) == nil {
		t.Fatal("the check made a buffer")
	}
	name, err := manager.MakeOwnBuffer(t.Context(), groups.Junk, 0, 128<<10, enoughRoom)
	if err != nil || name != "junk" {
		t.Fatalf("MakeOwnBuffer = %q, %v", name, err)
	}
	if err := manager.Active().NoPlaceFor(groups.Junk); err != nil {
		t.Error(err)
	}
	if got, want := manager.Active().OwnBuffers(groups.Junk), []OwnBuffer{{"junk", "128 KiB"}}; !slices.Equal(got, want) {
		t.Errorf("OwnBuffers = %v; want %v", got, want)
	}
	if cfg := site.read(rulesFilename); !equalConfigurations(cfg, manager.Active().Config) {
		t.Errorf("storage.yaml = %+v; want the active configuration", cfg)
	}

	// It is there now: no room is needed, and staged changes do not matter.
	if _, err := manager.AddMetabuf([]string{"other"}); err != nil {
		t.Fatal(err)
	}
	full := func(int64) error { return errors.New("full") }
	for _, size := range []int64{0, 128 << 10} {
		if name, err := manager.MakeOwnBuffer(t.Context(), groups.Junk, size, 1<<20, full); err != nil || name != "" {
			t.Errorf("a second MakeOwnBuffer of %d = %q, %v", size, name, err)
		}
	}
	if _, err := manager.MakeOwnBuffer(t.Context(), groups.Junk, 256<<10, 1<<20, full); err == nil || !strings.Contains(err.Error(), "with 128 KiB") {
		t.Errorf("another size = %v; want the size that is there", err)
	}
	if err := os.Remove(filepath.Join(site.dir, draftFilename)); err != nil {
		t.Fatal(err)
	}

	if err := manager.UndoOwnBuffer(t.Context(), groups.Junk, "junk"); err != nil {
		t.Fatal(err)
	}
	if cfg := site.read(rulesFilename); MetabufIndex(cfg.Metabufs, "junk") >= 0 || len(cfg.Buffers) != 1 || !equalConfigurations(cfg, manager.Active().Config) {
		t.Errorf("storage.yaml after the undo = %+v", cfg)
	}
	if files := site.files(); strings.Contains(files, "junk") {
		t.Errorf("after the undo:\n%s", files)
	}
}

// Each own group has a buffer of its own.
func TestOwnBuffersAreApart(t *testing.T) {
	manager := newTestSite(t).open()
	for _, group := range []string{groups.Junk, groups.Spam} {
		if name, err := manager.MakeOwnBuffer(t.Context(), group, 0, 64<<10, enoughRoom); err != nil || name != group {
			t.Fatalf("MakeOwnBuffer of %s = %q, %v", group, name, err)
		}
	}
	if err := manager.UndoOwnBuffer(t.Context(), groups.Spam, "spam"); err != nil {
		t.Fatal(err)
	}
	active := manager.Active()
	if active.NoPlaceFor(groups.Junk) != nil || active.NoPlaceFor(groups.Spam) == nil || !active.HoldsOnly("junk", groups.Junk) || active.HoldsOnly("junk", groups.Spam) {
		t.Errorf("after the undo for spam: %+v", active.Config)
	}
}

// A retired buffer keeps its name until it is removed, so the next one gets
// another.
func TestJunkGetsANewBufferBesideARetiredOne(t *testing.T) {
	manager := newTestSite(t).open()
	for _, want := range []string{"junk", "junk-2", "junk-3"} {
		name, err := manager.MakeOwnBuffer(t.Context(), groups.Junk, 0, 64<<10, enoughRoom)
		if err != nil || name != want {
			t.Fatalf("MakeOwnBuffer = %q, %v; want %s", name, err, want)
		}
		if got := manager.Active().activeMembers("junk"); !slices.Equal(got, []string{want}) {
			t.Errorf("active members of junk: %q", got)
		}
		if _, err := manager.RetireBuffer(t.Context(), []string{want}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestJunkBufferIsRefusedAndChangesNothing(t *testing.T) {
	stage := func(t *testing.T, _ *testSite, m *Manager) {
		if _, err := m.AddBuffer([]string{"other", "64KiB"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name    string
		prepare func(*testing.T, *testSite, *Manager)
		room    func(int64) error
		want    string
	}{
		{"staged changes", stage, enoughRoom, "gonn storage sync"},
		{"too little room", func(*testing.T, *testSite, *Manager) {}, func(int64) error { return errors.New("too little space") }, "too little space"},
		{"another use of the metabuf", func(t *testing.T, site *testSite, m *Manager) {
			for _, err := range []error{
				second(m.AddBuffer([]string{"junk", "64KiB"})),
				second(m.SetRule([]string{"spam", "alt.*", "junk", ""})),
				m.Sync(t.Context(), "", enoughRoom),
			} {
				if err != nil {
					t.Fatal(err)
				}
			}
		}, enoughRoom, `storage rule "spam" uses the metabuf junk`},
		{"another sync", func(_ *testing.T, _ *testSite, m *Manager) { m.syncing = true }, enoughRoom, "in progress"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			site := newTestSite(t)
			manager := site.open()
			tc.prepare(t, site, manager)
			before, files := manager.Active(), site.files()
			if _, err := manager.CheckOwnBuffer(groups.Junk, 0, 64<<10, tc.room); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("CheckOwnBuffer = %v; want %q", err, tc.want)
			}
			if name, err := manager.MakeOwnBuffer(t.Context(), groups.Junk, 0, 64<<10, tc.room); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("MakeOwnBuffer = %q, %v; want %q", name, err, tc.want)
			}
			if after := manager.Active(); !equalConfigurations(after.Config, before.Config) || site.files() != files {
				t.Errorf("after the refusal: %+v\n%s\nbefore: %+v\n%s", after.Config, site.files(), before.Config, files)
			}
		})
	}
}

// An allocation that fails leaves no file and no setting, and a file that is no
// buffer of the site is not taken.
func TestAFailedJunkBufferLeavesNothing(t *testing.T) {
	site := newTestSite(t)
	if err := spool.Create(filepath.Join(site.storage, "junk.cycbuff"), 64<<10); err != nil {
		t.Fatal(err)
	}
	manager := site.open()
	files := site.files()
	if _, err := manager.MakeOwnBuffer(t.Context(), groups.Junk, 0, 64<<10, enoughRoom); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("MakeOwnBuffer over a file = %v", err)
	}
	if err := os.Remove(filepath.Join(site.storage, "junk.cycbuff")); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.MakeOwnBuffer(t.Context(), groups.Junk, 16, 64<<10, enoughRoom); err == nil || !strings.Contains(err.Error(), "too small") {
		t.Errorf("MakeOwnBuffer of 16 bytes = %v", err)
	}
	if got := site.files(); got != strings.Replace(files, "junk.cycbuff\n", "", 1) {
		t.Errorf("the failures left\n%s\nwant\n%s", got, files)
	}
	if manager.syncing {
		t.Error("other storage changes are still refused")
	}
}

func second(_ string, err error) error { return err }
