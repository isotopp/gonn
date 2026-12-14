package tests

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gonn/internal/admission"
	"gonn/internal/article"
	"gonn/internal/counters"
	"gonn/internal/metadata"
)

// Retiring the current member ends its turn at once: the next active member
// becomes current, and the switch is recorded, so it holds across a
// restart. The retired member's articles stay readable, the rotation skips
// it, and its last active member cannot be retired while a rule names the
// metabuf.
func TestRetiringTheCurrentMemberSwitchesToTheNextAtOnce(t *testing.T) {
	t.Parallel()
	f := newRingFixture(t)
	// small 0-3, then large holds 4 and 5 and is current.
	f.file(0, 5)
	controlTestCommand(t, f.binary, f.site, true, "storage", "buffer", "retire", "large")
	f.stop()
	f.start()
	f.file(6, 9)
	f.expectPlaces(6, ringPlace{"medium", 0}, ringPlace{"medium", 1}, ringPlace{"medium", 2}, ringPlace{"small", 4})

	// small is current; retiring it leaves medium as the only active member.
	controlTestCommand(t, f.binary, f.site, true, "storage", "buffer", "retire", "small")
	if out := controlTestCommand(t, f.binary, f.site, false, "storage", "buffer", "retire", "medium"); !strings.Contains(out, `"ring"`) {
		t.Fatalf("retiring the last active member of ring was not refused for it: %q", out)
	}
	f.file(10, 10)
	f.expectMember(10, "medium")

	// small's fifth article wrapped over its first; medium's new turn
	// overwrote its oldest. The retired members keep everything else.
	if lost := f.unavailable(10); !slices.Equal(lost, []int{0, 6}) {
		t.Fatalf("unavailable articles = %v; want [0 6]", lost)
	}
}

// Members can be retired while feeds are filing. A retired member keeps its
// articles readable, a filing that chose a member just retired goes to the
// metabuf's next current member instead of being deferred, and once the
// retirements are done every new article lands in the remaining member.
func TestRetiringMembersWhileFeedsFile(t *testing.T) {
	t.Parallel()
	// The members hold every article of this test, so nothing is
	// overwritten and every article must stay readable.
	f := newRingFixtureOf(t, []ringMember{{"first", 6, 0}, {"second", 120, 0}, {"third", 120, 0}}, "ring fixture\r\n")
	// first 0-5, then second holds 6 and 7 and is current.
	f.file(0, 7)
	f.disconnect()

	const feeds, perFeed, base = 12, 8, 8
	var accepted atomic.Int32
	var done sync.WaitGroup
	for n := range feeds {
		conn, reader := dialIHAVEPeer(t, f.binary, f.site)
		defer conn.Close()
		done.Go(func() {
			for i := base + n*perFeed; i < base+(n+1)*perFeed; i++ {
				if err := offerRingArticle(conn, reader, ringID(i), f.article(i)); err != nil {
					t.Errorf("%s: %v", ringID(i), err)
					return
				}
				accepted.Add(1)
			}
		})
	}
	waitAccepted := func(count int32) {
		waitUntil(t, fmt.Sprintf("%d articles filed by the feeds", count), func() (bool, any) {
			n := accepted.Load()
			return n >= count, fmt.Sprintf("%d filed", n)
		})
	}
	// Retire the member before the current one, then the current one.
	waitAccepted(8)
	controlTestCommand(t, f.binary, f.site, true, "storage", "buffer", "retire", "first")
	waitAccepted(40)
	controlTestCommand(t, f.binary, f.site, true, "storage", "buffer", "retire", "second")
	done.Wait()
	if t.Failed() {
		t.FailNow()
	}
	last := base + feeds*perFeed
	f.file(last, last)

	db := f.openMetadata()
	filed := map[string]int{}
	for i := 0; i <= last; i++ {
		place, _ := f.place(db, i)
		filed[place.member]++
	}
	lastPlace, _ := f.place(db, last)
	_ = db.Close()
	if filed["first"] != 6 || filed["second"] < 2+40 || lastPlace.member != "third" {
		t.Fatalf("articles per member = %v, the last in %s; want 6 in first, at least 42 in second, the last in third", filed, lastPlace.member)
	}
	if lost := f.unavailable(last); len(lost) != 0 {
		t.Fatalf("unavailable articles = %v; want none", lost)
	}
}

// A filing that chose a member just before it was retired, and could not
// append before the retirement, retries in the metabuf's new current member
// instead of being deferred. The race is too narrow to provoke over the
// network, so the test files through the daemon's admission in process and
// holds the metadata store, which keeps an earlier filing inside the
// member's gate while the retirement waits for it.
func TestFilingThatLostTheRaceWithRetirementRetries(t *testing.T) {
	f := newRingFixtureOf(t, []ringMember{{"first", 2, 0}, {"second", 4, 0}, {"third", 4, 0}}, "ring fixture\r\n")
	// first 0-1, then second holds 2 and is current.
	f.file(0, 2)
	f.stop()

	server := retryTestServer(t, f.site, nil)
	intake := server.admission
	commit := func(i int, state admission.State) (admission.Committed, error) {
		raw := []byte(f.article(i))
		parsed, err := article.Parse(raw)
		if err != nil {
			return admission.Committed{}, err
		}
		return intake.Commit(t.Context(), state, admission.Article{
			Source: "test", Parsed: parsed, Raw: raw, Arrived: time.Now(),
			Filed: []string{"local.carried"}, Destination: "ring",
		})
	}
	type outcome struct {
		commit admission.Committed
		err    error
	}

	// Hold the metadata store, so the next filing keeps second's gate.
	held, hold := make(chan struct{}), make(chan struct{})
	// A failed wait releases the store too, so the test ends.
	release := sync.OnceFunc(func() { close(hold) })
	defer release()
	holder := make(chan error, 1)
	go func() {
		holder <- server.history.Record(t.Context(), metadata.Article{History: metadata.History{
			MessageID: "<holder@example.net>", ArrivedAt: time.Now(), PostedAt: f.date}}, "",
			func(*metadata.Filing) error { close(held); <-hold; return nil })
	}()
	<-held
	earlier := make(chan outcome, 1)
	go func() { c, err := commit(3, intake.State()); earlier <- outcome{c, err} }()
	// It holds second's gate once it waits to record its metadata.
	waitForGoroutine(t, "", "gonn/internal/metadata.(*Store).Record", "gonn/internal/admission.(*Service).Commit")
	// The later filing reads its snapshot before the retirement, which
	// then waits for the earlier filing to leave second's gate.
	snapshot := intake.State()
	retired := make(chan error, 1)
	go func() {
		_, err := server.storage.RetireBuffer(t.Context(), []string{"second"})
		retired <- err
	}()
	waitForGoroutine(t, "sync.RWMutex.Lock", "gonn/internal/storage.(*Manager).markRetired")
	// This filing chooses second and waits at its gate behind the retirement.
	later := make(chan outcome, 1)
	go func() { c, err := commit(4, snapshot); later <- outcome{c, err} }()
	waitForGoroutine(t, "sync.RWMutex.RLock", "gonn/internal/storage.(*Buffer).beginWrite")
	release()

	if err := <-holder; err != nil {
		t.Fatal(err)
	}
	if err := <-retired; err != nil {
		t.Fatal(err)
	}
	for i, filing := range map[int]chan outcome{3: earlier, 4: later} {
		if o := <-filing; o.err != nil || o.commit.Result != counters.TransferAccepted {
			t.Fatalf("filing %s = %v, %v; want accepted", ringID(i), o.commit.Result, o.err)
		}
	}
	for i, want := range map[int]string{3: "second", 4: "third"} {
		token, err := server.history.Token(t.Context(), ringID(i))
		if err != nil {
			t.Fatal(err)
		}
		if member := f.members[token.BufferID]; member != want {
			t.Fatalf("%s filed in %q; want %s", ringID(i), member, want)
		}
	}
}
