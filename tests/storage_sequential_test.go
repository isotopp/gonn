package tests

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"gonn/internal/metadata"
	"gonn/internal/sitefile"
	"gonn/internal/spool"
)

// ringMembers is the member list of the metabuf "ring" in list order. A
// member's data capacity holds records fixture articles plus spare bytes,
// a fraction of one article given by spare: half for small, a third for
// large, none for medium. A turn holds as many whole articles as fit in one
// capacity, so with clean writes each turn of a member stores records
// articles, and a turn with spare bytes ends short of the physical wrap.
var ringMembers = []ringMember{{"small", 4, 2}, {"large", 6, 3}, {"medium", 3, 0}}

type ringMember struct {
	name    string
	records int64
	spare   int64
}

// ringFixture is a daemon whose catch-all rule names the metabuf "ring".
// Every fixture article has the same length, so positions count records.
type ringFixture struct {
	t            *testing.T
	binary, site string
	date         time.Time
	body         string
	recordSize   int64
	members      map[[16]byte]string
	process      *os.Process
	stopped      <-chan error
	running      bool
	conn         net.Conn
	reader       *bufio.Reader
	// log, if set, receives the daemon's log in addition to stderr.
	log io.Writer
}

const ringDataStart = 3 * 4096 // spool header and cursor pages

func newRingFixture(t *testing.T) *ringFixture {
	t.Helper()
	return newRingFixtureOf(t, ringMembers, "ring fixture\r\n")
}

// newRingFixtureOf is a ring fixture whose metabuf "ring" has the given
// members and whose articles have the given body.
func newRingFixtureOf(t *testing.T, list []ringMember, body string) *ringFixture {
	t.Helper()
	f := &ringFixture{t: t, binary: buildControlTestBinary(t), site: shortControlTestDir(t),
		date: time.Now().Truncate(time.Second), body: body, members: make(map[[16]byte]string)}
	initControlTestSite(t, f.binary, f.site)
	f.recordSize = int64(len(relayedArticle(f.article(0), defaultPathIdentity))) + 28
	dir := filepath.Join(f.site, "storage")
	info, err := os.Stat(filepath.Join(dir, "default.cycbuff"))
	if err != nil {
		t.Fatal(err)
	}
	config := "buffers:\n  - {name: default, size: " + sitefile.FormatCapacity(info.Size()) + "}\n"
	var members string
	for _, member := range list {
		path := filepath.Join(dir, member.name+".cycbuff")
		size := ringDataStart + member.records*f.recordSize
		if member.spare != 0 {
			size += f.recordSize / member.spare
		}
		if err := spool.Create(path, size); err != nil {
			t.Fatal(err)
		}
		buffer, err := spool.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		f.members[buffer.ID()] = member.name
		if err := buffer.Close(); err != nil {
			t.Fatal(err)
		}
		config += "  - {name: " + member.name + ", size: " + sitefile.FormatCapacity(size) + "}\n"
		if members != "" {
			members += ", "
		}
		members += member.name
	}
	config += "metabufs:\n  - {name: default, members: [default]}\n  - {name: ring, members: [" + members + "]}\n" +
		"rules:\n  - {name: default, groups: '*', to: ring}\n"
	if err := os.WriteFile(filepath.Join(f.site, "storage.yaml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	f.start()
	t.Cleanup(f.stop)
	configureIHAVEPeer(t, f.binary, f.site)
	controlTestCommand(t, f.binary, f.site, true, "group", "add", "local.carried")
	return f
}

func ringID(i int) string { return fmt.Sprintf("<ring-%04d@example.net>", i) }

func (f *ringFixture) article(i int) string {
	return ihaveArticle(ringID(i), "local.carried", f.date, "", f.body)
}

func (f *ringFixture) start() {
	f.t.Helper()
	stderr := io.Writer(os.Stderr)
	if f.log != nil {
		stderr = io.MultiWriter(os.Stderr, f.log)
	}
	f.process, f.stopped = startLoggedControlTestProcess(f.t, f.binary, f.site, stderr)
	f.running = true
}

// stop shuts the daemon down cleanly.
func (f *ringFixture) stop() {
	f.t.Helper()
	if !f.running {
		return
	}
	f.disconnect()
	_ = f.process.Signal(syscall.SIGTERM)
	f.wait("stop")
}

// crash kills the daemon without letting it close its buffers.
func (f *ringFixture) crash() {
	f.t.Helper()
	f.disconnect()
	if err := f.process.Kill(); err != nil {
		f.t.Fatal(err)
	}
	f.wait("kill")
}

func (f *ringFixture) wait(action string) {
	f.t.Helper()
	f.running = false
	select {
	case <-f.stopped:
	case <-time.After(daemonGuard()):
		_ = f.process.Kill()
		<-f.stopped
		f.t.Fatalf("daemon did not exit after %s", action)
	}
}

func (f *ringFixture) disconnect() {
	if f.conn != nil {
		_ = f.conn.Close()
		f.conn, f.reader = nil, nil
	}
}

// file offers the articles numbered from first to last and expects each to
// be accepted.
func (f *ringFixture) file(first, last int) {
	f.t.Helper()
	if f.conn == nil {
		f.conn, f.reader = dialIHAVEPeer(f.t, f.binary, f.site)
	}
	for i := first; i <= last; i++ {
		offerArticle(f.t, f.conn, f.reader, ringID(i), f.article(i), 235)
	}
}

func (f *ringFixture) openMetadata() *metadata.Store {
	f.t.Helper()
	db, err := metadata.Open(f.t.Context(), filepath.Join(f.site, "storage", metadata.Filename))
	if err != nil {
		f.t.Fatal(err)
	}
	return db
}

// ringPlace is where an article was filed: a member and the record slot,
// its position counted in fixture records.
type ringPlace struct {
	member string
	slot   int64
}

func (p ringPlace) String() string { return fmt.Sprintf("%s#%d", p.member, p.slot) }

// place reports where the metadata says an article was filed.
func (f *ringFixture) place(db *metadata.Store, i int) (ringPlace, spool.Token) {
	f.t.Helper()
	token, err := db.Token(f.t.Context(), ringID(i))
	if err != nil {
		f.t.Fatalf("%s: %v", ringID(i), err)
	}
	member, ok := f.members[token.BufferID]
	if !ok {
		f.t.Fatalf("%s was filed outside the ring", ringID(i))
	}
	return ringPlace{member, token.Position / f.recordSize}, token
}

// expectPlaces checks the placement of the articles numbered from first.
func (f *ringFixture) expectPlaces(first int, want ...ringPlace) {
	f.t.Helper()
	db := f.openMetadata()
	defer db.Close()
	for n, expected := range want {
		if got, token := f.place(db, first+n); got != expected || token.Position%f.recordSize != 0 {
			f.t.Errorf("%s filed at %s (position %d); want %s", ringID(first+n), got, token.Position, expected)
		}
	}
}

// expectMember checks only the member of an article filed after a crash,
// when the reservation has moved positions off record boundaries.
func (f *ringFixture) expectMember(i int, member string) {
	f.t.Helper()
	db := f.openMetadata()
	defer db.Close()
	if got, token := f.place(db, i); got.member != member {
		f.t.Errorf("%s filed in %s at %d; want %s", ringID(i), got.member, token.Position, member)
	}
}

// unavailable stops the daemon and returns the numbers, from 0 to last, of
// the articles that can no longer be read.
func (f *ringFixture) unavailable(last int) []int {
	f.t.Helper()
	f.stop()
	dir := filepath.Join(f.site, "storage")
	buffers := make(map[[16]byte]*spool.Buffer)
	for id, name := range f.members {
		buffer, err := spool.Open(filepath.Join(dir, name+".cycbuff"))
		if err != nil {
			f.t.Fatal(err)
		}
		defer buffer.Close()
		buffers[id] = buffer
	}
	db := f.openMetadata()
	defer db.Close()
	var lost []int
	for i := 0; i <= last; i++ {
		token, err := db.Token(f.t.Context(), ringID(i))
		if errors.Is(err, spool.ErrUnavailable) {
			lost = append(lost, i)
			continue
		}
		if err != nil {
			f.t.Fatal(err)
		}
		buffer := buffers[token.BufferID]
		if buffer == nil {
			f.t.Fatalf("%s was filed outside the ring", ringID(i))
		}
		if available, err := buffer.Available(token); err != nil {
			f.t.Fatal(err)
		} else if !available {
			lost = append(lost, i)
		}
	}
	return lost
}

func turnPlaces(member string, first, last int64) []ringPlace {
	var places []ringPlace
	for slot := first; slot <= last; slot++ {
		places = append(places, ringPlace{member, slot})
	}
	return places
}

// A metabuf writes each member in list order for one turn of at most one
// capacity, then starts over with the first member. A turn ends before an
// article that would not fit, not at the physical wrap: small's turns hold
// four articles although half an article more fits before its wrap, so its
// later turns wrap physically inside the file. No turn overwrites its own
// articles, and the ring loses its articles strictly oldest first.
func TestMetabufWritesMembersInTurnsOfOneCapacity(t *testing.T) {
	t.Parallel()
	f := newRingFixture(t)
	// First round: small 0-3, large 4-9, medium 10-12.
	f.file(0, 12)
	f.expectPlaces(0, slices.Concat(
		turnPlaces("small", 0, 3), turnPlaces("large", 0, 5), turnPlaces("medium", 0, 2))...)
	// Each later turn starts where the member's previous turn ended and
	// overwrites only that member's oldest articles.
	f.file(13, 30)
	f.expectPlaces(13, slices.Concat(
		turnPlaces("small", 4, 7), turnPlaces("large", 6, 11), turnPlaces("medium", 3, 5),
		turnPlaces("small", 8, 11), turnPlaces("large", 12, 12))...)

	var oldest []int
	for i := range 18 {
		oldest = append(oldest, i)
	}
	if lost := f.unavailable(30); !slices.Equal(lost, oldest) {
		t.Fatalf("unavailable articles = %v; want the oldest %v", lost, oldest)
	}
}

// A metabuf resumes writing in the right member after a restart. A clean
// shutdown keeps every article and every position. A crash loses only what
// the spool reservation documents: a member whose reservation reaches past
// its capacity overwrites its oldest articles, and a member pushed past its
// turn end hands off. A recorded turn naming a member retired before the
// switch was recorded hands off to the next active member, as the
// retirement would have. A missing or invalid recorded turn starts over
// with the first member, for one capacity from its write position.
func TestMetabufResumesInTheRightMemberAfterRestart(t *testing.T) {
	t.Parallel()
	for _, scenario := range []struct {
		name      string
		filed     int
		interrupt func(*ringFixture)
		next      string
		place     *ringPlace
		lost      []int
	}{
		{name: "clean shutdown in the middle of a turn", filed: 5,
			interrupt: (*ringFixture).stop, next: "large", place: &ringPlace{"large", 2}},
		{name: "crash in the middle of a turn", filed: 5,
			interrupt: (*ringFixture).crash, next: "large"},
		{name: "crash at the end of a turn before the switch", filed: 3,
			interrupt: (*ringFixture).crash, next: "large", place: &ringPlace{"large", 0}},
		{name: "crash right after a switch", filed: 4,
			interrupt: (*ringFixture).crash, next: "large"},
		// After a full round, the reservations of large and medium reach
		// past their capacities and overwrite their first articles. The
		// next turn, small's, overwrites small's first article.
		{name: "crash at the end of a round", filed: 12,
			interrupt: (*ringFixture).crash, next: "small", lost: []int{0, 4, 10}},
		{name: "deleted metabuf state", filed: 5,
			interrupt: func(f *ringFixture) {
				f.stop()
				f.changeState(func(db *metadata.Store) error { return db.DeleteMetabufState(f.t.Context(), "ring") })
			},
			next: "small", place: &ringPlace{"small", 4}, lost: []int{0}},
		{name: "state naming a removed member", filed: 5,
			interrupt: func(f *ringFixture) {
				f.stop()
				f.changeState(func(db *metadata.Store) error {
					return db.SetMetabufTurn(f.t.Context(), "ring", metadata.MetabufTurn{Member: "removed", End: 6 * f.recordSize})
				})
			},
			next: "small", place: &ringPlace{"small", 4}, lost: []int{0}},
		{name: "state naming a member of another metabuf", filed: 5,
			interrupt: func(f *ringFixture) {
				f.stop()
				f.changeState(func(db *metadata.Store) error {
					return db.SetMetabufTurn(f.t.Context(), "ring", metadata.MetabufTurn{Member: "default", End: 1 << 30})
				})
			},
			next: "small", place: &ringPlace{"small", 4}, lost: []int{0}},
		{name: "state naming a member retired before the switch was recorded", filed: 5,
			interrupt: func(f *ringFixture) {
				controlTestCommand(f.t, f.binary, f.site, true, "storage", "buffer", "retire", "large")
				f.stop()
				f.changeState(func(db *metadata.Store) error {
					return db.SetMetabufTurn(f.t.Context(), "ring", metadata.MetabufTurn{Member: "large", End: 6 * f.recordSize})
				})
			},
			next: "medium", place: &ringPlace{"medium", 0}},
		{name: "state with a turn end past one capacity ahead", filed: 5,
			interrupt: func(f *ringFixture) {
				f.stop()
				f.changeState(func(db *metadata.Store) error {
					return db.SetMetabufTurn(f.t.Context(), "ring", metadata.MetabufTurn{Member: "large", End: 12 * f.recordSize})
				})
			},
			next: "small", place: &ringPlace{"small", 4}, lost: []int{0}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()
			f := newRingFixture(t)
			f.file(0, scenario.filed)
			scenario.interrupt(f)
			f.start()
			next := scenario.filed + 1
			f.file(next, next)
			if scenario.place != nil {
				f.expectPlaces(next, *scenario.place)
			} else {
				f.expectMember(next, scenario.next)
			}
			if lost := f.unavailable(next); !slices.Equal(lost, scenario.lost) {
				t.Fatalf("unavailable articles = %v; want %v", lost, scenario.lost)
			}
		})
	}
}

// changeState edits the metadata database while the daemon is stopped.
func (f *ringFixture) changeState(change func(*metadata.Store) error) {
	f.t.Helper()
	db := f.openMetadata()
	defer db.Close()
	if err := change(db); err != nil {
		f.t.Fatal(err)
	}
}

// Concurrent filings never write past the end of a turn: the ring holds
// exactly the records a serial feed would leave.
func TestConcurrentFilingsKeepTurnsAtTheWrap(t *testing.T) {
	t.Parallel()
	f := newRingFixture(t)
	const feeds, perFeed = 3, 6
	type feed struct {
		conn   net.Conn
		reader *bufio.Reader
	}
	var connections []feed
	for range feeds {
		conn, reader := dialIHAVEPeer(t, f.binary, f.site)
		defer conn.Close()
		connections = append(connections, feed{conn, reader})
	}
	var done sync.WaitGroup
	for n, c := range connections {
		done.Go(func() {
			for i := n * perFeed; i < (n+1)*perFeed; i++ {
				if err := offerRingArticle(c.conn, c.reader, ringID(i), f.article(i)); err != nil {
					t.Errorf("%s: %v", ringID(i), err)
					return
				}
			}
		})
	}
	done.Wait()
	if t.Failed() {
		t.FailNow()
	}
	last := feeds*perFeed - 1
	// The places are read once the daemon has stopped. While it runs, its
	// wrap sweep (every 10 s) clears the references of overwritten
	// articles, and an overwritten article then has no place; a race-built
	// daemon on a busy machine reaches the first sweep during the feed.
	lost := f.unavailable(last)
	db := f.openMetadata()
	var kept []string
	for i := 0; i <= last; i++ {
		if !slices.Contains(lost, i) {
			place, _ := f.place(db, i)
			kept = append(kept, place.String())
		}
	}
	_ = db.Close()
	var want []string
	for _, place := range slices.Concat(turnPlaces("small", 4, 7), turnPlaces("large", 1, 6), turnPlaces("medium", 0, 2)) {
		want = append(want, place.String())
	}
	slices.Sort(kept)
	slices.Sort(want)
	if len(lost) != 5 || !slices.Equal(kept, want) {
		t.Fatalf("after concurrent filing, %v were lost and the ring keeps %v; want 5 lost and %v", lost, kept, want)
	}
}

func offerRingArticle(conn net.Conn, reader *bufio.Reader, id, raw string) error {
	expect := func(want string) error {
		line, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		if len(line) < 4 || line[:4] != want+" " {
			return fmt.Errorf("got %q; want %s", line, want)
		}
		return nil
	}
	if _, err := fmt.Fprintf(conn, "IHAVE %s\r\n", id); err != nil {
		return err
	}
	if err := expect("335"); err != nil {
		return err
	}
	if _, err := fmt.Fprint(conn, raw, ".\r\n"); err != nil {
		return err
	}
	return expect("235")
}
