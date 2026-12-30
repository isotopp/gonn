package admission_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gonn/internal/admission"
	"gonn/internal/article"
	"gonn/internal/articles"
	"gonn/internal/articles/articlestest"
	"gonn/internal/checkgroups"
	"gonn/internal/counters"
	"gonn/internal/metadata"
	"gonn/internal/site"
)

// reviewSite is an admission service over a site directory and its stores,
// with a clock the test sets.
type reviewSite struct {
	t        *testing.T
	dir      string
	history  *articles.Store
	controls *metadata.Store
	service  *admission.Service
	// checkgroups and checkgroupsCap are the checkgroups limits start
	// passes; zero selects the defaults.
	checkgroups    checkgroups.Limits
	checkgroupsCap int64

	mu  sync.Mutex
	now time.Time
}

func newReviewSite(t *testing.T, limit int) *reviewSite {
	t.Helper()
	s := openReviewSite(t, t.TempDir())
	s.start(limit)
	return s
}

// openReviewSite opens the stores of a site in dir, for start.
func openReviewSite(t *testing.T, dir string) *reviewSite {
	t.Helper()
	controls, err := metadata.Open(t.Context(), filepath.Join(dir, "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controls.Close() })
	return &reviewSite{
		t: t, dir: dir, history: articlestest.Open(t, dir, articles.Options{}), controls: controls,
		now: time.Unix(1740123000, 0),
	}
}

// start makes a new service from the site's group file, as the daemon does.
func (s *reviewSite) start(limit int) {
	s.t.Helper()
	catalogue, pending, err := admission.ReadGroups(s.dir)
	if err != nil {
		s.t.Fatal(err)
	}
	if err := admission.MovePendingControls(s.t.Context(), s.dir, s.controls, catalogue, pending); err != nil {
		s.t.Fatal(err)
	}
	if err := admission.TimeCarriedGroups(s.t.Context(), s.controls, catalogue, s.clock()); err != nil {
		s.t.Fatal(err)
	}
	s.service = admission.New(admission.Options{
		Site: s.dir, History: s.history, Controls: s.controls, Groups: catalogue, MaxPendingControls: limit, Now: s.clock,
		Articles:    site.ArticleSettings{HistoryWindow: 240 * time.Hour},
		Checkgroups: s.checkgroups, MaxPendingCheckgroupsBytes: s.checkgroupsCap,
	})
}

func (s *reviewSite) clock() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now
}

func (s *reviewSite) advance(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = s.now.Add(d)
}

// accept finishes an accepted control message, as a feed's transfer does
// once it is filed.
func (s *reviewSite) accept(id, control string) {
	parsed := parsedControl(id, control)
	s.service.Finish(s.t.Context(), admission.Article{Parsed: parsed}, admission.Committed{Result: counters.TransferAccepted})
	s.advance(time.Second)
}

func parsedControl(id, control string) article.Parsed {
	return article.Parsed{MessageID: id, Headers: textproto.MIMEHeader{"Control": {control}}}
}

func (s *reviewSite) list(args ...string) string {
	s.t.Helper()
	listed, err := s.service.ListControls(s.t.Context(), args)
	if err != nil {
		s.t.Fatal(err)
	}
	return listed.Text()
}

func (s *reviewSite) groupFile() string {
	s.t.Helper()
	data, err := os.ReadFile(filepath.Join(s.dir, "groups.yaml"))
	if err != nil {
		s.t.Fatal(err)
	}
	return string(data)
}

// listGroups returns the carried groups as group list does.
func (s *reviewSite) listGroups() admission.GroupList {
	s.t.Helper()
	list, err := s.service.ListGroups(nil)
	if err != nil {
		s.t.Fatal(err)
	}
	return list
}

func (s *reviewSite) carry(name string) {
	s.t.Helper()
	if _, err := s.service.SetGroup([]string{name, "false"}, true); err != nil {
		s.t.Fatal(err)
	}
}

// captureLog sends the default logger's output to a buffer for the test.
func captureLog(t *testing.T) *lockedBuffer {
	t.Helper()
	logged := &lockedBuffer{}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logged, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return logged
}

type lockedBuffer struct {
	mu   sync.Mutex
	data bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.data.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.data.String()
}

func (b *lockedBuffer) count(message string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.Count(b.data.String(), message)
}

// Controls are listed oldest first after a count line, and the group file
// is not written. A newer control for the same group replaces the older.
func TestControlsAreListedWithoutWritingTheGroupFile(t *testing.T) {
	s := newReviewSite(t, 100)
	s.carry("local.carried")
	before := s.groupFile()

	var want strings.Builder
	for i := range 20 {
		id := fmt.Sprintf("<new%d@example.net>", i)
		s.accept(id, fmt.Sprintf("newgroup local.g%d", i))
		fmt.Fprintf(&want, "%s\tnewgroup local.g%d\tnot checked\n", id, i)
	}
	// One for a carried group comes before those for others.
	s.accept("<remove@example.net>", "rmgroup local.carried")
	const remove = "<remove@example.net>\trmgroup local.carried\tnot checked\n"
	if listed := s.list(); listed != "pending: 21 of at most 100\n"+remove+want.String() {
		t.Fatalf("listed:\n%s", listed)
	}
	if after := s.groupFile(); after != before {
		t.Fatalf("group file changed from\n%s\nto\n%s", before, after)
	}

	// A newer newgroup for local.g0 replaces the first, and moves to the
	// end of the list.
	s.accept("<again@example.net>", "newgroup local.g0 moderated")
	listed := s.list()
	if strings.Contains(listed, "<new0@example.net>") || !strings.HasSuffix(listed, "<again@example.net>\tnewgroup local.g0 moderated\tnot checked\n") ||
		!strings.HasPrefix(listed, "pending: 21 of at most 100\n") {
		t.Fatalf("listed after a replacement:\n%s", listed)
	}
	if listed := s.list("2"); listed != "pending: 21 of at most 100, listing the first 2\n"+
		remove+"<new1@example.net>\tnewgroup local.g1\tnot checked\n" {
		t.Fatalf("listed with a limit:\n%s", listed)
	}
	for _, bad := range [][]string{{"0"}, {"-1"}, {"many"}, {"1", "2"}} {
		if _, err := s.service.ListControls(t.Context(), bad); err == nil {
			t.Errorf("ListControls(%q) accepted", bad)
		}
	}

	// Which controls are pending is unchanged: no newgroup for a carried
	// group in its current state, no rmgroup for an uncarried group.
	s.accept("<noop-new@example.net>", "newgroup local.carried")
	s.accept("<noop-remove@example.net>", "rmgroup local.absent")
	if listed := s.list(); strings.Contains(listed, "noop") {
		t.Fatalf("listed a control that changes nothing:\n%s", listed)
	}
}

// Past the limit a control for a new group is not listed, and a warning is
// logged at most once a minute while the list is full. A control that
// replaces a pending entry is still listed.
func TestFullControlListWarnsOncePerMinute(t *testing.T) {
	logged := captureLog(t)
	s := newReviewSite(t, 2)
	const warning = "pending control list full"
	s.accept("<a@example.net>", "newgroup local.a")
	s.accept("<b@example.net>", "newgroup local.b")
	for i := range 5 {
		s.accept(fmt.Sprintf("<over%d@example.net>", i), fmt.Sprintf("newgroup local.over%d", i))
	}
	if n := logged.count(warning); n != 1 {
		t.Fatalf("%d warnings within a minute, want 1", n)
	}
	s.accept("<b-again@example.net>", "newgroup local.b moderated")
	if listed := s.list(); listed != "pending: 2 of at most 2\n<a@example.net>\tnewgroup local.a\tnot checked\n<b-again@example.net>\tnewgroup local.b moderated\tnot checked\n" {
		t.Fatalf("listed:\n%s", listed)
	}
	s.advance(time.Minute)
	s.accept("<late@example.net>", "newgroup local.late")
	s.accept("<later@example.net>", "newgroup local.later")
	if n := logged.count(warning); n != 2 {
		t.Fatalf("%d warnings after a minute, want 2", n)
	}
	if _, err := s.service.ReviewControl(t.Context(), []string{"<a@example.net>"}, false); err != nil {
		t.Fatal(err)
	}
	s.accept("<room@example.net>", "newgroup local.room")
	if listed := s.list(); !strings.Contains(listed, "<room@example.net>") {
		t.Fatalf("not listed once there was room:\n%s", listed)
	}
}

const legacyGroupFile = `groups:
    - name: local.admin
    - name: local.old
pending:
    - message-id: <create@example.net>
      command: newgroup
      group: local.review
      moderated: true
    - message-id: <ignore@example.net>
      command: newgroup
      group: local.ignored
    - message-id: <remove@example.net>
      command: rmgroup
      group: local.old
`

// Entries pending in an old group file move to the metadata store on
// start, in their order, and the file is rewritten once without them.
// Approve and ignore work on them.
func TestPendingControlsMoveOutOfTheGroupFile(t *testing.T) {
	logged := captureLog(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "groups.yaml"), []byte(legacyGroupFile), 0600); err != nil {
		t.Fatal(err)
	}
	s := openReviewSite(t, dir)
	s.start(1)

	const want = "pending: 3 of at most 1\n" +
		"<create@example.net>\tnewgroup local.review moderated\tnot checked\n" +
		"<ignore@example.net>\tnewgroup local.ignored\tnot checked\n" +
		"<remove@example.net>\trmgroup local.old\tnot checked\n"
	if listed := s.list(); listed != want {
		t.Fatalf("listed after the move:\n%s", listed)
	}
	moved := s.groupFile()
	if strings.Contains(moved, "pending") || !strings.Contains(moved, "local.old") {
		t.Fatalf("group file after the move:\n%s", moved)
	}
	if n := logged.count("moved pending control messages"); n != 1 {
		t.Fatalf("%d move messages logged, want 1", n)
	}
	// A second start moves nothing and leaves the file alone.
	s.start(1)
	if after := s.groupFile(); after != moved || s.list() != want {
		t.Fatalf("second start changed the group file or the list:\n%s", after)
	}
	if n := logged.count("moved pending control messages"); n != 1 {
		t.Fatalf("%d move messages logged, want 1", n)
	}

	for _, review := range []struct {
		id      string
		approve bool
	}{{"<create@example.net>", true}, {"<ignore@example.net>", false}, {"<remove@example.net>", true}} {
		if _, err := s.service.ReviewControl(t.Context(), []string{review.id}, review.approve); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.service.ReviewControl(t.Context(), []string{"<create@example.net>"}, true); err == nil {
		t.Fatal("approved a reviewed control again")
	}
	if listed := s.list(); listed != "pending: 0 of at most 1\n" {
		t.Fatalf("listed after review:\n%s", listed)
	}
	if listed := s.listGroups().Text(); listed != "local.admin\tunmoderated\nlocal.review\tmoderated (wrapped)\n" {
		t.Fatalf("catalogue after review:\n%s", listed)
	}

	// A group file that has a pending list again is moved again on a
	// reload, not refused.
	if err := os.WriteFile(filepath.Join(dir, "groups.yaml"), []byte(legacyGroupFile), 0600); err != nil {
		t.Fatal(err)
	}
	reload, err := s.service.PrepareGroupsReload()
	if err != nil {
		t.Fatal(err)
	}
	reload.Commit()
	if listed := s.list(); listed != want {
		t.Fatalf("listed after a reload of a pending list:\n%s", listed)
	}
	if after := s.groupFile(); strings.Contains(after, "pending") {
		t.Fatalf("group file after the reload:\n%s", after)
	}
}

// A control message accepted while a reload holds the groups is judged
// against the reloaded catalogue, after the reload publishes.
func TestGroupsReloadKeepsControlMessageAcceptedMeanwhile(t *testing.T) {
	s := newReviewSite(t, 10)
	s.carry("local.admin")

	reload, err := s.service.PrepareGroupsReload()
	if err != nil {
		t.Fatal(err)
	}
	defer reload.Discard()
	const id = "<Create.Group@example.net>"
	remembered := make(chan struct{})
	go func() {
		parsed := article.Parsed{MessageID: id, Headers: textproto.MIMEHeader{"Control": {"newgroup local.review"}}}
		s.service.Finish(context.Background(), admission.Article{Parsed: parsed}, admission.Committed{Result: counters.TransferAccepted})
		close(remembered)
	}()
	select {
	case <-remembered:
		t.Fatal("control message remembered while the reload held the groups")
	case <-time.After(50 * time.Millisecond):
	}
	reload.Commit()
	<-remembered

	if listed := s.list(); listed != "pending: 1 of at most 10\n"+id+"\tnewgroup local.review\tnot checked\n" {
		t.Fatalf("pending after reload = %q", listed)
	}
	if file := s.groupFile(); strings.Contains(file, "pending") {
		t.Fatalf("group file has a pending list:\n%s", file)
	}
}
