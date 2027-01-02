package userdb_test

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/userdb"
)

func sessionHash(name string) [sha256.Size]byte { return sha256.Sum256([]byte(name)) }

// A session lasts for 30 days after its last use. That time is written at
// most once an hour, so the session can end up to an hour early.
func TestSessionEndsWithoutUse(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		set := userdb.Open(t.TempDir())
		defer closeSet(t, set)
		db := borrow(t, set, alice)
		defer db.Return()
		if err := db.AddSession(t.Context(), sessionHash("phone"), "mark"); err != nil {
			t.Fatal(err)
		}
		use := func(wantRenewed bool) {
			t.Helper()
			mark, renewed, err := db.UseSession(t.Context(), sessionHash("phone"))
			if err != nil || mark != "mark" || renewed != wantRenewed {
				t.Fatalf("UseSession = %q, %v, %v; want the mark and renewed %v", mark, renewed, err, wantRenewed)
			}
		}
		use(false)
		time.Sleep(time.Hour - time.Second)
		use(false)
		time.Sleep(time.Second)
		use(true)
		use(false)
		for range 3 {
			time.Sleep(userdb.SessionLifetime - time.Second)
			use(true)
		}
		if _, _, err := db.UseSession(t.Context(), sessionHash("other")); !errors.Is(err, userdb.ErrNoSession) {
			t.Fatalf("an unknown session: %v; want ErrNoSession", err)
		}
		time.Sleep(userdb.SessionLifetime)
		if _, _, err := db.UseSession(t.Context(), sessionHash("phone")); !errors.Is(err, userdb.ErrNoSession) {
			t.Fatalf("after 30 days without use: %v; want ErrNoSession", err)
		}
	})
}

// A session can be used although the time of its use cannot be written, such
// as on a full disk: reading must go on there.
func TestSessionIsUsableWithoutItsRenewal(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		set := userdb.Open(dir)
		defer closeSet(t, set)
		db := borrow(t, set, alice)
		defer db.Return()
		if err := db.AddSession(t.Context(), sessionHash("phone"), "mark"); err != nil {
			t.Fatal(err)
		}
		file, err := sql.Open("sqlite", filepath.Join(dir, alice+".sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if _, err := file.ExecContext(t.Context(), "CREATE TRIGGER full BEFORE UPDATE ON sessions BEGIN SELECT RAISE(FAIL, 'disk is full'); END"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Hour)
		for range 2 {
			if mark, renewed, err := db.UseSession(t.Context(), sessionHash("phone")); err != nil || mark != "mark" || renewed {
				t.Errorf("UseSession = %q, %v, %v; want the mark, not renewed", mark, renewed, err)
			}
		}
	})
}

// A new session ends those made with another password, and the one unused for
// the longest time when there are too many.
func TestSessionsAreBounded(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		set := userdb.Open(t.TempDir())
		defer closeSet(t, set)
		db := borrow(t, set, alice)
		defer db.Return()
		add := func(name, mark string) {
			t.Helper()
			if err := db.AddSession(t.Context(), sessionHash(name), mark); err != nil {
				t.Fatal(err)
			}
		}
		expect := func(name string, want bool) {
			t.Helper()
			_, _, err := db.UseSession(t.Context(), sessionHash(name))
			if err != nil && !errors.Is(err, userdb.ErrNoSession) {
				t.Fatal(err)
			}
			if got := err == nil; got != want {
				t.Fatalf("session %s is there = %v; want %v", name, got, want)
			}
		}
		for i := range userdb.MaxSessions {
			add(fmt.Sprint(i), "old")
			time.Sleep(time.Second)
		}
		time.Sleep(time.Hour)
		expect("0", true) // the oldest, but used last
		add("new", "old")
		expect("0", true)
		expect("1", false)
		expect("2", true)

		add("after the change", "new password")
		expect("0", false)
		expect("new", false)
		expect("after the change", true)

		if err := db.RemoveSession(t.Context(), sessionHash("after the change")); err != nil {
			t.Fatal(err)
		}
		expect("after the change", false)
	})
}
