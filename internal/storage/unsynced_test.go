package storage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/groups"
)

// noSync makes every sync of the site directory fail, but no other step of a save: a
// directory that gonn may write to and not read can hold a new file and cannot be
// opened. The end is that of the fault.
func (s *testSite) noSync() (end func()) {
	s.t.Helper()
	if os.Geteuid() == 0 {
		s.t.Skip("root can open any directory")
	}
	set := func(mode os.FileMode) {
		if err := os.Chmod(s.dir, mode); err != nil {
			s.t.Fatal(err)
		}
	}
	set(0o300)
	s.t.Cleanup(func() { _ = os.Chmod(s.dir, 0o700) })
	return func() { set(0o700) }
}

// restart closes the storage and opens it again, as a start of gonn does.
func (s *testSite) restart(m *Manager) *Manager {
	s.t.Helper()
	_ = m.Close()
	return s.open()
}

func must(t *testing.T, errs ...error) {
	t.Helper()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// changesOfStorage are the commands that save storage.yaml. Each works on a site of
// newRingSite, after what it needs.
var changesOfStorage = []struct {
	name    string
	prepare func(*testing.T, *Manager)
	run     func(*testing.T, *Manager) error
	silent  bool // Without an error.
}{
	{name: "sync", prepare: stage, run: func(t *testing.T, m *Manager) error { return m.Sync(t.Context(), "", enoughRoom) }},
	{name: "sync that removes a metabuf", prepare: func(t *testing.T, m *Manager) {
		must(t, second(m.AddMetabuf([]string{"spare"})), m.Sync(t.Context(), "", enoughRoom), second(m.RemoveMetabuf([]string{"spare"})))
	}, run: func(t *testing.T, m *Manager) error { return m.Sync(t.Context(), "", enoughRoom) }},
	{name: "junk", run: func(t *testing.T, m *Manager) error {
		return second(m.MakeOwnBuffer(t.Context(), groups.Junk, 0, 64<<10, enoughRoom))
	}},
	{name: "undo of junk", prepare: func(t *testing.T, m *Manager) {
		must(t, second(m.MakeOwnBuffer(t.Context(), groups.Junk, 0, 64<<10, enoughRoom)))
	}, run: func(t *testing.T, m *Manager) error { return m.UndoOwnBuffer(t.Context(), groups.Junk, "junk") }, silent: true},
	{name: "retire", run: func(t *testing.T, m *Manager) error { return second(m.RetireBuffer(t.Context(), []string{"second"})) }},
	{name: "retire with staged changes", prepare: stage, run: func(t *testing.T, m *Manager) error {
		return second(m.RetireBuffer(t.Context(), []string{"second"}))
	}},
	{name: "automatic removal", prepare: retireSecond, run: func(t *testing.T, m *Manager) error {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.markAutoRemove("second")
	}},
	{name: "remove", prepare: retireSecond, run: func(t *testing.T, m *Manager) error {
		return second(m.RemoveBuffer(t.Context(), []string{"second"}))
	}},
}

func retireSecond(t *testing.T, m *Manager) {
	t.Helper()
	must(t, second(m.RetireBuffer(t.Context(), []string{"second"})))
}

// The new storage.yaml is in place, and only the sync of its directory failed. The
// change is then done, with an error that says so: gonn goes by what the file says, has
// all buffers that it names, goes on to change the storage, and starts again.
func TestAChangeThatTheDiskDoesNotConfirmIsDone(t *testing.T) {
	for _, change := range changesOfStorage {
		t.Run(change.name, func(t *testing.T) {
			site, manager := newRingSite(t)
			if change.prepare != nil {
				change.prepare(t, manager)
			}
			before := manager.Active().Config
			end := site.noSync()
			err := change.run(t, manager)
			end()
			fault, isFault := errors.AsType[*Fault](err)
			if change.silent && err != nil || !change.silent && (!isFault || !strings.Contains(fault.Words, "a power failure may undo it") || strings.Contains(fault.Words, site.dir)) {
				t.Errorf("the error: %v; %+v", err, fault)
			}
			check := func(when string, manager *Manager) {
				t.Helper()
				active := manager.Active()
				if saved := site.read(rulesFilename); equalConfigurations(active.Config, before) || !equalConfigurations(active.Config, saved) || len(active.Buffers) != len(saved.Buffers) {
					t.Fatalf("%s gonn has %+v\nand storage.yaml %+v", when, active.Config, saved)
				}
				for _, buffer := range active.Config.Buffers {
					if _, err := os.Stat(manager.bufferPath(buffer.Name)); err != nil {
						t.Errorf("%s: %v", when, err)
					}
				}
			}
			check("after the change", manager)
			if _, err := manager.AddMetabuf([]string{"next"}); err != nil {
				t.Errorf("the next change: %v", err)
			}
			manager = site.restart(manager)
			check("after a restart", manager)
			must(t, manager.Sync(t.Context(), "", enoughRoom))
			for _, name := range []string{".second.cycbuff.removing", ".local.cycbuff.pending", ".junk.cycbuff.pending"} {
				if strings.Contains(site.files(), name) {
					t.Errorf("a restart leaves %s", name)
				}
			}
		})
	}
}

// A power failure after such a change can bring the old files back. gonn starts with
// them, and the same change works.
func TestAPowerFailureUndoesAChangeThatWasNotConfirmed(t *testing.T) {
	for _, change := range changesOfStorage {
		t.Run(change.name, func(t *testing.T) {
			site, manager := newRingSite(t)
			if change.prepare != nil {
				change.prepare(t, manager)
			}
			old, before := map[string][]byte{}, manager.Active().Config
			for _, name := range []string{rulesFilename, draftFilename} {
				old[name], _ = os.ReadFile(filepath.Join(site.dir, name))
			}
			end := site.noSync()
			_ = change.run(t, manager)
			end()
			_ = manager.Close()
			for name, content := range old {
				if content == nil {
					_ = os.Remove(filepath.Join(site.dir, name))
				} else {
					site.write(name, string(content))
				}
			}
			if change.silent { // Of several saves, only the last can be undone here.
				return
			}
			manager = site.open()
			if !equalConfigurations(manager.Active().Config, before) {
				t.Fatalf("gonn has %+v; want %+v", manager.Active().Config, before)
			}
			if err := change.run(t, manager); err != nil {
				t.Errorf("the same change again: %v", err)
			}
		})
	}
}

// If storage.yaml cannot be saved at all, all is as before.
func TestAChangeThatCannotBeSavedIsNotDone(t *testing.T) {
	for _, change := range changesOfStorage {
		t.Run(change.name, func(t *testing.T) {
			site, manager := newRingSite(t)
			if change.prepare != nil {
				change.prepare(t, manager)
			}
			before, files := manager.Active().Config, site.files()
			end := site.noSync()
			if err := os.Chmod(site.dir, 0o500); err != nil {
				t.Fatal(err)
			}
			err := change.run(t, manager)
			end()
			if err == nil || !equalConfigurations(manager.Active().Config, before) || site.files() != files {
				t.Errorf("%v\n%s\nwant\n%s", err, site.files(), files)
			}
			manager = site.restart(manager)
			if err := change.run(t, manager); err != nil {
				t.Errorf("after a restart: %v", err)
			}
		})
	}
}

// What is staged is staged, also if the disk does not confirm it.
func TestStagingThatTheDiskDoesNotConfirm(t *testing.T) {
	site, manager := newRingSite(t)
	end := site.noSync()
	_, err := manager.AddMetabuf([]string{"local"})
	end()
	if fault, ok := errors.AsType[*Fault](err); !ok || !strings.HasPrefix(fault.Words, "the change is staged, but") {
		t.Errorf("AddMetabuf = %#v", err)
	}
	if MetabufIndex(site.read(draftFilename).Metabufs, "local") < 0 {
		t.Error("it is not staged")
	}
}

// leftRemoval removes the buffer second, whose file stays.
func leftRemoval(t *testing.T) (*testSite, *Manager, string) {
	t.Helper()
	site, manager := newRingSite(t)
	retireSecond(t, manager)
	end := site.noSync()
	_, err := manager.RemoveBuffer(t.Context(), []string{"second"})
	end()
	marker := bufferRemovalPath(manager.bufferPath("second"))
	if _, there := os.Stat(marker); err == nil || there != nil {
		t.Fatalf("RemoveBuffer = %v, and its file: %v", err, there)
	}
	return site, manager, marker
}

// The file that a removal could not delete goes before a new buffer gets its name. If it
// cannot go, there is no new buffer, and gonn starts in either case.
func TestANewBufferWithTheNameOfOneWhoseFileIsLeft(t *testing.T) {
	site, manager, marker := leftRemoval(t)
	must(t, second(manager.AddBuffer([]string{"second", "128KiB", "default"})))
	files := site.files()
	end := site.noSync()
	err := manager.Sync(t.Context(), "", enoughRoom)
	end()
	if fault, ok := errors.AsType[*Fault](err); !ok || !strings.Contains(fault.Words, "earlier buffer second") || site.files() != files {
		t.Errorf("with a file that must stay: %v\n%s", err, site.files())
	}
	must(t, manager.Sync(t.Context(), "", enoughRoom))
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the earlier file: %v", err)
	}
	if buffer := site.restart(manager).Active().Buffers["second"]; buffer == nil || buffer.Size() != 128<<10 {
		t.Errorf("after a restart: %+v", buffer)
	}
}

// Both files are there, which gonn does not make. It starts with the one in use, and
// deletes neither.
func TestAStartWithTwoFilesForABuffer(t *testing.T) {
	site, manager := newRingSite(t)
	id := manager.Active().Buffers["second"].ID()
	marker := bufferRemovalPath(manager.bufferPath("second"))
	must(t, os.WriteFile(marker, []byte("unknown"), 0o600))
	manager = site.restart(manager)
	if manager.Active().Buffers["second"].ID() != id {
		t.Error("another file is in use")
	}
	retireSecond(t, manager)
	_, err := manager.RemoveBuffer(t.Context(), []string{"second"})
	if fault, ok := errors.AsType[*Fault](err); !ok || !strings.Contains(fault.Words, filepath.Base(marker)) {
		t.Errorf("RemoveBuffer = %v", err)
	}
	must(t, os.Remove(marker), second(manager.RemoveBuffer(t.Context(), []string{"second"})))
}

// A removal failed, and its file could not get its name back either. It is the file of
// the buffer in use, so the next removal takes it, and a start gives it its name.
func TestARemovalAfterOneThatFailedHalfway(t *testing.T) {
	for _, restart := range []bool{false, true} {
		site, manager := newRingSite(t)
		retireSecond(t, manager)
		marker := bufferRemovalPath(manager.bufferPath("second"))
		must(t, os.Rename(manager.bufferPath("second"), marker))
		if restart {
			manager = site.restart(manager)
		}
		must(t, second(manager.RemoveBuffer(t.Context(), []string{"second"})))
		if files := site.files(); strings.Contains(files, "second") {
			t.Errorf("left:\n%s", files)
		}
	}
}
