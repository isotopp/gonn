package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/spool"
)

// stage stages a buffer in a new metabuf with a rule for it.
func stage(t *testing.T, manager *Manager) {
	t.Helper()
	for _, err := range []error{
		second(manager.AddBuffer([]string{"local", "64KiB"})),
		second(manager.SetRule([]string{"local", "local.*", "local", ""})),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func plan(t *testing.T, manager *Manager, room func(int64) error) SyncPlan {
	t.Helper()
	plan, err := manager.PlanSync(room)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestThePlanOfASync(t *testing.T) {
	site := newTestSite(t)
	manager := site.open()
	if nothing := plan(t, manager, enoughRoom); nothing.Refusal != "" || nothing.Bytes != 0 || nothing.Rules.Proposed != nil || len(nothing.Makes) != 0 {
		t.Errorf("nothing staged: %+v", nothing)
	}
	stage(t, manager)
	files := site.files()
	asked := int64(0)
	got := plan(t, manager, func(need int64) error { asked = need; return nil })
	if want := []PlannedBuffer{{"local", "local", 64 << 10}}; !slices.Equal(got.Makes, want) || got.Bytes != 64<<10 || asked != 64<<10 ||
		!slices.Equal(got.MakesMetabufs, []string{"local"}) || len(got.DeletesMetabufs) != 0 || len(got.Rules.Proposed.Rules) != 2 || got.Refusal != "" {
		t.Errorf("a buffer, a metabuf and a rule: %+v; asked for room for %d", got, asked)
	}
	if again := plan(t, manager, enoughRoom); again.Shown != got.Shown || site.files() != files {
		t.Error("the plan changed something")
	}
	if full := plan(t, manager, func(int64) error { return errors.New("too little space") }); full.Refusal != "too little space" || len(full.Makes) != 1 {
		t.Errorf("a full disk: %+v", full)
	}
	if err := manager.Sync(t.Context(), got.Shown, enoughRoom); err != nil {
		t.Fatal(err)
	}

	// A metabuf without buffers and rules goes, and needs no room.
	if _, err := manager.AddMetabuf([]string{"spare"}); err != nil {
		t.Fatal(err)
	}
	if err := manager.Sync(t.Context(), "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.RemoveMetabuf([]string{"spare"}); err != nil {
		t.Fatal(err)
	}
	if got := plan(t, manager, nil); !slices.Equal(got.DeletesMetabufs, []string{"spare"}) || got.Bytes != 0 || got.Refusal != "" {
		t.Errorf("a metabuf that goes: %+v", got)
	}
}

// Nobody applies or drops what they have not seen, and a disk that is too small changes
// nothing.
func TestSyncRefusesAnotherStateAndASmallDisk(t *testing.T) {
	site := newTestSite(t)
	manager := site.open()
	stage(t, manager)
	seen := plan(t, manager, enoughRoom).Shown
	refused := func(what string, err error, words string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), words) {
			t.Errorf("%s: %v; want %q", what, err, words)
		}
	}
	files := site.files()
	refused("a small disk", manager.Sync(t.Context(), seen, func(need int64) error { return fmt.Errorf("no room for %d", need) }), "no room for 65536")
	if got := site.files(); got != files || manager.Active().Buffers["local"] != nil {
		t.Errorf("a small disk changed something:\n%s", got)
	}

	if _, err := manager.AddMetabuf([]string{"other"}); err != nil {
		t.Fatal(err)
	}
	files = site.files()
	refused("another staged change", manager.Sync(t.Context(), seen, enoughRoom), "changed meanwhile")
	refused("another staged change", second(manager.Discard(seen)), "changed meanwhile")
	if got := site.files(); got != files {
		t.Errorf("a refused sync or discard changed something:\n%s", got)
	}

	// The storage in effect counts too: a plan is what changes in that.
	seen = plan(t, manager, enoughRoom).Shown
	manager.mu.Lock()
	active := manager.Active()
	active.Config = cloneConfiguration(active.Config)
	active.Config.Rules[0].Name = "renamed"
	manager.activate(active)
	manager.mu.Unlock()
	refused("another rule in effect", second(manager.Discard(seen)), "changed meanwhile")
}

func TestDiscard(t *testing.T) {
	site := newTestSite(t)
	manager := site.open()
	if out, err := manager.Discard(""); err != nil || out != "nothing is staged\n" {
		t.Errorf("nothing staged: %q, %v", out, err)
	}
	before := site.files()
	stage(t, manager)
	if out, err := manager.Discard(plan(t, manager, enoughRoom).Shown); err != nil || out != "dropped the staged changes\n" || site.files() != before {
		t.Errorf("Discard = %q, %v\n%s", out, err, site.files())
	}

	// An edit that cannot be read is dropped the same way, and the plan says what is wrong
	// without the path.
	site.write(draftFilename, "buffers: []\n---\nbuffers: []\n")
	broken := plan(t, manager, enoughRoom)
	if broken.Rules != nil || broken.Refusal != draftFilename+" must contain one storage document" {
		t.Errorf("the plan of a broken file: %+v", broken)
	}
	if _, err := manager.ListRules(); err == nil || !strings.Contains(err.Error(), site.dir) {
		t.Errorf("the command does not say which file: %v", err)
	}
	if _, err := manager.Discard(broken.Shown); err != nil || site.files() != before {
		t.Errorf("Discard = %v\n%s", err, site.files())
	}

	manager.syncing = true
	if _, err := manager.Discard(""); !errors.Is(err, errSyncing) {
		t.Errorf("during a sync: %v", err)
	}
}

// gonn was killed while a sync made buffers. What is there counts as space that is taken,
// and goes with the staged changes. A file that no sync made stays.
func TestDiscardDeletesHalfMadeBuffers(t *testing.T) {
	site := newTestSite(t)
	manager := site.open()
	before := site.files()
	stage(t, manager)
	if _, err := manager.AddBuffer([]string{"linked", "64KiB"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"local", "linked"} {
		if err := spool.Create(stagedBufferPath(manager.bufferPath(name)), 64<<10); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Link(stagedBufferPath(manager.bufferPath("linked")), manager.bufferPath("linked")); err != nil {
		t.Fatal(err)
	}
	if got := plan(t, manager, enoughRoom); got.Bytes != 0 || len(got.Makes) != 2 {
		t.Errorf("the plan after the crash: %+v", got)
	}
	foreign := filepath.Join(site.storage, "foreign.cycbuff")
	if err := os.WriteFile(foreign, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Discard(""); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(foreign); err != nil {
		t.Errorf("a file that no sync made: %v", err)
	}
	if got := site.files(); got != before {
		t.Errorf("after the discard:\n%s", got)
	}
}

// What the browser may see of an error has no path of the server.
func TestFaultsHaveWordsWithoutPaths(t *testing.T) {
	site, manager := newRingSite(t)
	stage(t, manager)
	check := func(what string, err error) {
		t.Helper()
		fault, ok := errors.AsType[*Fault](err)
		if !ok || strings.Contains(fault.Words, site.dir) || !strings.Contains(err.Error(), site.dir) {
			t.Errorf("%s: %#v", what, err)
		}
	}
	if err := os.WriteFile(manager.bufferPath("local"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	check("a file in the way", manager.Sync(t.Context(), "", enoughRoom))
	if err := os.Remove(manager.bufferPath("local")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(manager.bufferPath("local"), 0o700); err != nil {
		t.Fatal(err)
	}
	check("a directory in the way", manager.Sync(t.Context(), "", enoughRoom))
	site.edit()
	check("an edit that is not loaded", second(manager.AddMetabuf([]string{"x"})))
	if got := plan(t, manager, enoughRoom); got.Refusal != notLoaded {
		t.Errorf("the plan with an edit that is not loaded: %q", got.Refusal)
	}
}

func TestARuleIsOneLine(t *testing.T) {
	manager := newTestSite(t).open()
	for _, args := range [][]string{{"a", "comp.*,\nalt.*", "trash", ""}, {"a\nb", "comp.*", "trash", ""}, {"a b", "comp.*", "trash", ""}} {
		if _, err := manager.SetRule(args); err == nil {
			t.Errorf("%q was staged", args)
		}
	}
	for _, name := range []string{"a\nb", "a\n", "a b", ""} {
		if second(manager.AddBuffer([]string{name, "64KiB"})) == nil || second(manager.AddMetabuf([]string{name})) == nil {
			t.Errorf("%q was staged", name)
		}
	}
}

type progress struct {
	mu   sync.Mutex
	seen [][2]int64
}

func (p *progress) Result(any) {}
func (p *progress) Progress(done, total int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seen = append(p.seen, [2]int64{done, total})
}

func TestTheProgressOfASync(t *testing.T) {
	manager := newTestSite(t).open()
	stage(t, manager)
	if _, err := manager.AddBuffer([]string{"more", "64KiB", "local"}); err != nil {
		t.Fatal(err)
	}
	var got progress
	if err := manager.Sync(control.WithReporter(t.Context(), &got), "", enoughRoom); err != nil {
		t.Fatal(err)
	}
	if want := [][2]int64{{0, 2}, {1, 2}, {2, 2}}; !reflect.DeepEqual(got.seen, want) {
		t.Errorf("progress %v; want %v", got.seen, want)
	}
}

// A drain says how far it is, and what is left when it fails in between.
func TestTheProgressAndTheFailureOfADrain(t *testing.T) {
	manager, history := openBroken(t)
	const count = 130 // More than a batch.
	name := ""
	for n := range count {
		active := manager.Active()
		token, release, err := manager.Store(t.Context(), active, "default", []byte("article\r\n"), spool.Token{})
		if err != nil {
			t.Fatal(err)
		}
		at := time.Now()
		err = history.ArticleStore.(*articles.Store).Record(t.Context(), articles.Article{
			History: articles.History{MessageID: fmt.Sprintf("<%d@example.net>", n), PostedAt: at, ArrivedAt: at},
			Body:    &articles.BodyMetadata{Token: token, Newsgroups: []string{"a"}, FiledGroups: []string{"a"}},
		}, nil)
		release()
		if err != nil {
			t.Fatal(err)
		}
		for member, buffer := range active.Buffers {
			if buffer.ID() == token.BufferID {
				name = member
			}
		}
	}
	broken := errors.New("cannot read /srv/news")
	history.unread.Store(&broken)
	_, err := manager.DrainBuffer(t.Context(), []string{name})
	if fault, ok := errors.AsType[*Fault](err); !ok || !errors.Is(err, broken) || !strings.Contains(fault.Words, "drain it again") || strings.Contains(fault.Words, "/srv") {
		t.Errorf("a drain that fails: %#v", err)
	}
	history.unread.Store(nil)
	var got progress
	if out, err := manager.DrainBuffer(control.WithReporter(t.Context(), &got), []string{name}); err != nil || !strings.HasPrefix(out, "expired ") {
		t.Fatalf("the next drain = %q, %v", out, err)
	}
	if want := [][2]int64{{0, count}, {64, count}, {129, count}}; !reflect.DeepEqual(got.seen, want) {
		t.Errorf("progress %v; want %v", got.seen, want)
	}
}
