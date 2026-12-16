package tests

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	"gonn/internal/articles"
	"gonn/internal/articles/articlestest"
	"gonn/internal/spool"
)

// historyID returns the history ID of fixture article i, which must still
// be referenced in the ring.
func (f *ringFixture) historyID(i int) int64 {
	f.t.Helper()
	id, found := f.reference(i)
	if !found {
		f.t.Fatalf("%s is no longer referenced", ringID(i))
	}
	return id
}

// reference returns the history ID of fixture article i if the ring still
// references it.
func (f *ringFixture) reference(i int) (int64, bool) {
	f.t.Helper()
	db := f.openArticles()
	defer db.Close()
	for id := range f.members {
		refs, err := db.BufferReferencesAfter(f.t.Context(), id, 0, math.MaxInt64, 1000)
		if err != nil {
			f.t.Fatal(err)
		}
		for _, ref := range refs {
			if ref.MessageID == ringID(i) {
				return ref.HistoryID, true
			}
		}
	}
	return 0, false
}

func (f *ringFixture) expectHorizon(want int64) {
	f.t.Helper()
	db := f.openArticles()
	defer db.Close()
	expectHorizon(f.t, db, want)
}

func expectHorizon(t *testing.T, db articleStore, want int64) {
	t.Helper()
	if got, err := db.MetabufHorizon(t.Context(), "ring"); err != nil || got != want {
		t.Fatalf("ring horizon = %d, %v; want %d", got, err, want)
	}
}

// The ring horizon starts at zero and stays there while nothing has been
// overwritten. Expiry raises it to the newest article the ring has
// overwritten, and it survives a restart. The ring loses articles 0 to 17
// to articles 13 to 30 (see TestMetabufWritesMembersInTurnsOfOneCapacity).
func TestExpiryRaisesRingHorizonToNewestOverwrittenArticle(t *testing.T) {
	t.Parallel()
	f := newRingFixture(t)
	f.expectHorizon(0)
	f.file(0, 12)
	controlTestCommand(t, f.binary, f.site, true, "storage", "expire")
	f.expectHorizon(0)

	f.file(13, 29)
	newest := f.historyID(17)
	f.file(30, 30)
	controlTestCommand(t, f.binary, f.site, true, "storage", "expire")
	f.expectHorizon(newest)

	f.stop()
	f.start()
	f.expectHorizon(newest)
}

// A wrap-sweep pass raises the ring horizon as expiry does.
func TestWrapSweepRaisesRingHorizon(t *testing.T) {
	t.Parallel()
	f := newRingFixture(t)
	f.file(0, 29)
	newest := f.historyID(17)
	f.file(30, 30)
	f.stop()

	server := retryTestServer(t, f.site, nil)
	sweeper := server.storage.NewWrapSweeper()
	if _, err := sweeper.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	expectHorizon(t, server.history, newest)
}

// Clearing a withdrawn article or draining a member does not move the ring
// horizon: nothing has been overwritten. The ring files articles 0 to 3 in
// small and 4 and 5 in large.
func TestWithdrawalsAndDrainsKeepRingHorizon(t *testing.T) {
	t.Parallel()
	f := newRingFixture(t)
	f.file(0, 5)
	const cancel = "<ring-cancel@example.net>"
	offerArticle(t, f.conn, f.reader, cancel,
		ihaveArticle(cancel, "local.carried", f.date, "Control: cancel "+ringID(5)+"\r\n", "withdraw\r\n"), 235)
	controlTestCommand(t, f.binary, f.site, true, "storage", "expire")
	f.expectCleared(5)
	f.expectHorizon(0)

	controlTestCommand(t, f.binary, f.site, true, "storage", "buffer", "retire", "small")
	controlTestCommand(t, f.binary, f.site, true, "storage", "buffer", "drain", "small")
	controlTestCommand(t, f.binary, f.site, true, "storage", "expire")
	f.expectCleared(0, 1, 2, 3)
	f.expectHorizon(0)
}

// expectCleared checks that the fixture articles no longer have a body
// reference.
func (f *ringFixture) expectCleared(cleared ...int) {
	f.t.Helper()
	db := f.openArticles()
	defer db.Close()
	for _, i := range cleared {
		if known, article := articlestest.Lookup(f.t, db.Store, ringID(i)); !known || article != nil {
			f.t.Errorf("%s: known %v, article %+v; want history without a body", ringID(i), known, article)
		}
		for buffer := range f.members {
			if err := db.VisitBufferReferences(f.t.Context(), buffer, func(ref articles.BufferReference) error {
				if ref.MessageID == ringID(i) {
					f.t.Errorf("%s reference was not cleared: %+v", ringID(i), ref)
				}
				return nil
			}); err != nil {
				f.t.Fatal(err)
			}
		}
		if _, err := db.Token(f.t.Context(), ringID(i)); !errors.Is(err, spool.ErrUnavailable) {
			f.t.Errorf("%s token lookup = %v; want unavailable", ringID(i), err)
		}
	}
}

// A retired member receives no writes, so whatever it has overwritten it
// overwrote while it was active, and that raises the ring horizon like an
// overwrite in an active member. Article 17 in large is the newest the
// ring overwrites; the newest overwritten article in a member still active
// is 16, in small. A member retired right after overwriting 17 raises the
// horizon to 17 at the next expiry or wrap-sweep pass.
func TestOverwritesInARetiredMemberRaiseRingHorizon(t *testing.T) {
	t.Parallel()
	for name, clear := range map[string]func(*ringFixture){
		"expiry": func(f *ringFixture) {
			controlTestCommand(f.t, f.binary, f.site, true, "storage", "expire")
		},
		"wrap sweep": (*ringFixture).sweep,
	} {
		t.Run(name, func(t *testing.T) {
			f := newRingFixture(t)
			f.file(0, 29)
			newest := f.historyID(17)
			// The daemon sweeps every ten seconds. A restart puts the next
			// pass far enough away to retire large before it clears 17.
			f.stop()
			f.start()
			f.file(30, 30)
			controlTestCommand(t, f.binary, f.site, true, "storage", "buffer", "retire", "large")
			if _, found := f.reference(17); !found {
				t.Skip("the wrap sweep cleared article 17 before large was retired")
			}
			clear(f)
			f.expectCleared(17)
			f.expectHorizon(newest)
		})
	}
}

// A record a crash tore is damaged, not overwritten. Expiry clears its
// reference but leaves the ring horizon alone, so a retired member keeps
// its articles. The ring files articles 0 to 3 in small and 4 and 5 in
// large; small is retired, and the daemon crashes before it syncs large.
func TestTornRecordKeepsRingHorizon(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_SYNC_INTERVAL", "1h")
	setDaemonEnv(t, "GONN_SYNC_BYTES", "1GiB")
	f := newRingFixture(t)
	f.file(0, 5)
	controlTestCommand(t, f.binary, f.site, true, "storage", "buffer", "retire", "small")
	torn := f.token(4)
	f.crash()
	f.damage("large", torn)

	f.start()
	controlTestCommand(t, f.binary, f.site, true, "storage", "expire")
	f.expectCleared(4)
	f.expectHorizon(0)
	f.expectReferenced(0, 3)
	f.expectReferenced(5, 5)

	f.stop()
	f.start()
	controlTestCommand(t, f.binary, f.site, true, "storage", "expire")
	f.expectHorizon(0)
	f.expectReferenced(0, 3)
	f.expectReferenced(5, 5)
}

// token returns the storage token of fixture article i.
func (f *ringFixture) token(i int) spool.Token {
	f.t.Helper()
	db := f.openArticles()
	defer db.Close()
	token, err := db.Token(f.t.Context(), ringID(i))
	if err != nil {
		f.t.Fatal(err)
	}
	return token
}

// damage flips one byte of the payload of the record token names in the
// member's file, as a torn write leaves it. The daemon must not be running.
func (f *ringFixture) damage(member string, token spool.Token) {
	f.t.Helper()
	file, err := os.OpenFile(filepath.Join(f.site, "storage", member+".cycbuff"), os.O_RDWR, 0)
	if err != nil {
		f.t.Fatal(err)
	}
	defer file.Close()
	const recordHeader = 28
	var b [1]byte
	at := ringDataStart + token.Position + recordHeader
	if _, err := file.ReadAt(b[:], at); err != nil {
		f.t.Fatal(err)
	}
	b[0] ^= 0xff
	if _, err := file.WriteAt(b[:], at); err != nil {
		f.t.Fatal(err)
	}
}
