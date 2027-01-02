package tests

import (
	"bufio"
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/spool"
	"github.com/isotopp/gonn/internal/storage"
)

// A member added to a running metabuf goes into the rotation directly after
// the current member and becomes current as soon as the sync activates it.
// A feed filing while the sync runs is never deferred, the next article
// lands in the new member, and every article filed before the addition
// stays available until the new member has been filled once. The rotation
// then continues with the member that followed the one current at the add.
func TestAddedMemberBecomesCurrentAtTheWritePoint(t *testing.T) {
	t.Parallel()
	f := newRingFixture(t)
	// small 0-3, large 4-5: large is current with four slots left.
	f.file(0, 5)

	// A feed files while the member is added. It stops at the end of
	// medium's first turn at the latest, so nothing is overwritten.
	const lastFed = 12
	conn, reader := dialIHAVEPeer(t, f.binary, f.site)
	defer conn.Close()
	synced := make(chan struct{})
	fed := make(chan int)
	go func() {
		last := 5
		defer func() { fed <- last }()
		for i := 6; i <= lastFed; i++ {
			select {
			case <-synced:
				return
			default:
			}
			if err := offerRingArticle(conn, reader, ringID(i), f.article(i)); err != nil {
				t.Errorf("%s during the sync: %v", ringID(i), err)
				return
			}
			last = i
			// Pacing: spread the few articles over the add and sync, so
			// that some are filed while they run.
			time.Sleep(daemonWait(10 * time.Millisecond))
		}
	}()
	controlTestCommand(t, f.binary, f.site, true, "storage", "buffer", "add", "extra", "--size", "16KiB", "--metabuf", "ring")
	controlTestCommand(t, f.binary, f.site, true, "storage", "sync")
	close(synced)
	last := <-fed
	if t.Failed() {
		t.FailNow()
	}

	// The next article lands in the new member.
	next := last + 1
	f.file(next, next)
	f.stop()
	extra, err := spool.Open(filepath.Join(f.site, "storage", "extra.cycbuff"))
	if err != nil {
		t.Fatal(err)
	}
	f.members[extra.ID()] = "extra"
	if err := extra.Close(); err != nil {
		t.Fatal(err)
	}
	db := f.openArticles()
	first := -1
	var before ringPlace
	for i := 0; i <= next; i++ {
		place, _ := f.place(db, i)
		if place.member == "extra" {
			first = i
			break
		}
		before = place
	}
	_ = db.Close()
	if first < 0 {
		t.Fatalf("%s was not filed in the added member", ringID(next))
	}
	f.expectPlaces(0, slices.Concat(turnPlaces("small", 0, 3), turnPlaces("large", 0, 5), turnPlaces("medium", 0, 2))[:first]...)
	f.expectPlaces(first, turnPlaces("extra", 0, int64(next-first))...)

	// The member list in storage.yaml puts the new member right after the
	// member that was current when the sync activated it.
	cfg, err := storage.ReadConfiguration(filepath.Join(f.site, "storage.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	members := cfg.Metabufs[storage.MetabufIndex(cfg.Metabufs, "ring")].Members
	want := []string{"small", "large", "medium"}
	want = slices.Insert(want, slices.Index(want, before.member)+1, "extra")
	if !slices.Equal(members, want) {
		t.Fatalf("ring members after the add = %v; want %v, extra after %s", members, want, before.member)
	}

	// Filling the new member once loses nothing. The article after that
	// goes to the member that follows the new one.
	records := int((16<<10 - ringDataStart) / f.recordSize)
	fill := first + records - 1
	f.start()
	f.file(next+1, fill)
	f.expectPlaces(first, turnPlaces("extra", 0, int64(records-1))...)
	if lost := f.unavailable(fill); len(lost) != 0 {
		t.Fatalf("articles %v became unavailable before the added member was filled", lost)
	}
	f.start()
	f.file(fill+1, fill+1)
	f.expectMember(fill+1, want[(slices.Index(want, "extra")+1)%len(want)])
}

// Filings that took their storage snapshot before a sync added a member, and
// that wait for the metabuf while the sync makes the new member current,
// are filed under the new configuration. They are not deferred, and they do
// not move the metabuf away from the new member.
func TestFilingsRacingAnAddKeepTheNewMemberCurrent(t *testing.T) {
	t.Parallel()
	f := newRingFixture(t)
	const feeds = 8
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
	// The new member has room for far more than the feeds file during the sync:
	// once it is full, its turn ends.
	controlTestCommand(t, f.binary, f.site, true, "storage", "buffer", "add", "extra", "--size", "32MiB", "--metabuf", "ring")
	synced := make(chan struct{})
	var done sync.WaitGroup
	var filed atomic.Int64
	for n, c := range connections {
		done.Go(func() {
			for i := n * 10000; ; i++ {
				select {
				case <-synced:
					return
				default:
				}
				if err := offerRingArticle(c.conn, c.reader, ringID(i), f.article(i)); err != nil {
					t.Errorf("%s during the sync: %v", ringID(i), err)
					return
				}
				filed.Add(1)
			}
		})
	}
	waitUntil(t, "every feed filing", func() (bool, any) {
		n := filed.Load()
		return n >= feeds, fmt.Sprintf("%d articles filed", n)
	})
	controlTestCommand(t, f.binary, f.site, true, "storage", "sync")
	close(synced)
	done.Wait()
	if t.Failed() {
		t.FailNow()
	}

	const next = feeds * 10000
	f.file(next, next)
	f.stop()
	extra, err := spool.Open(filepath.Join(f.site, "storage", "extra.cycbuff"))
	if err != nil {
		t.Fatal(err)
	}
	f.members[extra.ID()] = "extra"
	if err := extra.Close(); err != nil {
		t.Fatal(err)
	}
	f.expectMember(next, "extra")
}
