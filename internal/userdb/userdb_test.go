package userdb_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/userdb"
)

const (
	alice = "f6f2859421fa0b73e7ce6e4432b2e1af"
	bob   = "00112233445566778899aabbccddeeff"
)

// Settings are kept in the account's file over a restart.
func TestSettingsSurviveARestart(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "users")
		set := userdb.Open(dir)
		change(t, set, alice, `{"name": "Älice", "passed": true, "old": 1}`)
		change(t, set, alice, `{"passed": false, "old": null}`)
		closeSet(t, set)

		set = userdb.Open(dir)
		defer closeSet(t, set)
		if got, want := settings(t, set, alice), `{"name":"Älice","passed":false}`; got != want {
			t.Fatalf("settings = %s; want %s", got, want)
		}
		if got := settings(t, set, bob); got != `{}` {
			t.Fatalf("another account's settings = %s; want none", got)
		}
	})
}

// A value that is no JSON, or settings over 64 KiB in total, change nothing.
func TestSettingsAreLimited(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		set := userdb.Open(t.TempDir())
		defer closeSet(t, set)
		db := borrow(t, set, alice)
		defer db.Return()
		// A name of 2 bytes and a value of 65,534 fill the 65,536 exactly.
		full := map[string]json.RawMessage{"ab": json.RawMessage(`"` + strings.Repeat("x", 65532) + `"`)}
		if err := db.ChangeSettings(t.Context(), full); err != nil {
			t.Fatalf("64 KiB of settings: %v", err)
		}
		if err := db.ChangeSettings(t.Context(), changes(t, `{"ab": 1, "c": 2}`)); err != nil {
			t.Fatal(err)
		}
		full["ab"] = json.RawMessage(`"` + strings.Repeat("x", 65531) + `"`)
		if err := db.ChangeSettings(t.Context(), full); !errors.Is(err, userdb.ErrSettingsTooLarge) {
			t.Fatalf("64 KiB and one byte: %v; want ErrSettingsTooLarge", err)
		}
		if err := db.ChangeSettings(t.Context(), map[string]json.RawMessage{"ab": json.RawMessage("{")}); err == nil {
			t.Fatal("a value that is no JSON was accepted")
		}
		if got, want := settingsOf(t, db), `{"ab":1,"c":2}`; got != want {
			t.Fatalf("settings after refused changes = %s; want %s", got, want)
		}
	})
}

// An open database stays open until nobody has borrowed it for ten minutes.
func TestIdleDatabaseIsClosed(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		set := userdb.Open(dir)
		defer closeSet(t, set)
		expect := func(when string, want bool) {
			t.Helper()
			synctest.Wait()
			if isOpen(t, dir, alice) != want {
				t.Fatalf("%s: open = %v; want %v", when, !want, want)
			}
		}
		first, second := borrow(t, set, alice), borrow(t, set, alice)
		first.Return()
		first.Return()
		time.Sleep(time.Hour)
		expect("while borrowed", true)
		second.Return()
		time.Sleep(10*time.Minute - time.Second)
		expect("before ten idle minutes", true)
		change(t, set, alice, `{"a": 1}`)
		time.Sleep(10*time.Minute - time.Second)
		expect("before ten idle minutes since the last use", true)
		time.Sleep(time.Second)
		expect("after ten idle minutes", false)
		if got := settings(t, set, alice); got != `{"a":1}` {
			t.Fatalf("settings after closing = %s", got)
		}
	})
}

// At most 64 databases are open. Beyond that the one unused longest is
// closed, and when all are borrowed, the next caller waits for a return or
// the end of its context.
func TestOpenDatabasesAreLimited(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		set := userdb.Open(dir)
		defer closeSet(t, set)
		account := func(i int) string { return fmt.Sprintf("%032x", i) }
		var borrowed []*userdb.DB
		for i := range 64 {
			borrowed = append(borrowed, borrow(t, set, account(i)))
		}
		borrow(t, set, account(5)).Return() // shared, so it needs no place
		if got := set.Count(); got != 64 {
			t.Errorf("%d databases open, want 64", got)
		}

		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		if _, err := set.Borrow(ctx, account(64)); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("borrow a 65th database: %v; want the context's end", err)
		}
		waited := make(chan error, 1)
		go func() {
			db, err := set.Borrow(t.Context(), account(64))
			if err == nil {
				db.Return()
			}
			waited <- err
		}()
		synctest.Wait()
		select {
		case err := <-waited:
			t.Fatalf("a 65th database did not wait: %v", err)
		default:
		}
		borrowed[7].Return()
		if err := <-waited; err != nil {
			t.Fatalf("borrow after a return: %v", err)
		}
		if isOpen(t, dir, account(7)) || !isOpen(t, dir, account(64)) {
			t.Fatal("the returned database did not make room for the waiting caller")
		}

		for i, db := range borrowed {
			time.Sleep(time.Second)
			if i != 3 {
				db.Return()
			}
		}
		borrowed[3].Return()
		borrow(t, set, account(64)).Return()
		borrow(t, set, account(7)).Return()
		for i := range 65 {
			if want := i != 0; isOpen(t, dir, account(i)) != want {
				t.Errorf("database %d open = %v; want %v", i, !want, want)
			}
		}
	})
}

// An account ID nobody has, or one that is no ID, opens and creates nothing
// and takes no open database's place.
func TestBorrowExistingCreatesNothing(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "users")
		set := userdb.Open(dir)
		defer closeSet(t, set)
		if _, err := set.BorrowExisting(t.Context(), alice); !errors.Is(err, userdb.ErrNoDatabase) {
			t.Fatalf("borrow an unknown account: %v; want ErrNoDatabase", err)
		}
		for _, id := range []string{"", "../" + alice[3:], alice[1:], alice + "0", strings.ToUpper(alice), alice[:31] + "/", alice[:31] + "\n"} {
			for name, borrow := range map[string]func(context.Context, string) (*userdb.DB, error){
				"Borrow": set.Borrow, "BorrowExisting": set.BorrowExisting,
			} {
				if _, err := borrow(t.Context(), id); !errors.Is(err, userdb.ErrNoDatabase) {
					t.Errorf("%s(%q): %v; want ErrNoDatabase", name, id, err)
				}
			}
			if err := set.Remove(id); err == nil {
				t.Errorf("Remove(%q) succeeded", id)
			}
		}
		if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("the directory was created: %v", err)
		}
		change(t, set, alice, `{"a": 1}`)
		db, err := set.BorrowExisting(t.Context(), alice)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Return()
		if got := settingsOf(t, db); got != `{"a":1}` {
			t.Fatalf("settings = %s", got)
		}
	})
}

// Remove deletes a database at once, also while it is borrowed. Its
// borrowers get ErrNoDatabase, and giving it back harms no later database
// of the same ID.
func TestRemoveWhileBorrowed(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		set := userdb.Open(dir)
		if err := set.Remove(alice); err != nil {
			t.Fatalf("remove an account without a database: %v", err)
		}
		change(t, set, alice, `{"a": 1}`)
		old := borrow(t, set, alice)
		if err := set.Remove(alice); err != nil {
			t.Fatal(err)
		}
		if names := files(t, dir); len(names) != 0 {
			t.Fatalf("files after the removal: %q", names)
		}
		if err := old.ChangeSettings(t.Context(), changes(t, `{"b": 2}`)); !errors.Is(err, userdb.ErrNoDatabase) {
			t.Fatalf("change a removed database: %v; want ErrNoDatabase", err)
		}
		if _, err := set.BorrowExisting(t.Context(), alice); !errors.Is(err, userdb.ErrNoDatabase) {
			t.Fatalf("borrow a removed database: %v; want ErrNoDatabase", err)
		}
		change(t, set, alice, `{"c": 3}`)
		old.Return()
		change(t, set, alice, `{"d": 4}`)
		closeSet(t, set)
		set = userdb.Open(dir)
		if got, want := settings(t, set, alice), `{"c":3,"d":4}`; got != want {
			t.Fatalf("settings of the new database = %s; want %s", got, want)
		}
		if err := set.Remove(alice); err != nil {
			t.Fatal(err)
		}
		closeSet(t, set)
		if names := files(t, dir); len(names) != 0 {
			t.Fatalf("files after removing an idle database: %q", names)
		}
	})
}

// RemoveExcept deletes the databases of other accounts, and no file that is
// not exactly named as one.
func TestRemoveExceptKeepsAccountsAndOtherFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const carol = "cccccccccccccccccccccccccccccccc"
	keep := []string{
		alice + ".sqlite", alice + ".sqlite-wal", alice + ".sqlite-shm",
		bob + ".sqlite.bak", "old-" + bob + ".sqlite", strings.Repeat("E", 32) + ".sqlite",
		bob, "notes.txt",
	}
	for _, name := range slices.Concat(keep, []string{
		bob + ".sqlite", bob + ".sqlite-wal", bob + ".sqlite-shm",
		// What a crash in the middle of a removal or a creation leaves.
		carol + ".sqlite-wal", carol + ".sqlite-journal",
	}) {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	directory := strings.Repeat("d", 32) + ".sqlite"
	if err := os.Mkdir(filepath.Join(dir, directory), 0700); err != nil {
		t.Fatal(err)
	}
	keep = append(keep, directory)

	set := userdb.Open(dir)
	defer closeSet(t, set)
	if err := set.RemoveExcept([]string{alice}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(keep)
	if names := files(t, dir); !slices.Equal(names, keep) {
		t.Fatalf("files = %q; want %q", names, keep)
	}
	if err := userdb.Open(filepath.Join(dir, "missing")).RemoveExcept(nil); err != nil {
		t.Fatalf("without a directory: %v", err)
	}
}

// A file that cannot be used is refused and stays as it is. It is logged
// with the account ID, once a minute, and the other accounts go on.
func TestUnusableFileConcernsOneAccount(t *testing.T) {
	log := captureLog(t)
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, alice+".sqlite")
		write := func(statement string) {
			t.Helper()
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(statement); err != nil {
				t.Fatal(err)
			}
		}
		for _, test := range []struct {
			name, reason string
			prepare      func()
		}{
			{"damaged", "file is not a database", func() {
				if err := os.WriteFile(path, bytes.Repeat([]byte("damaged "), 1024), 0600); err != nil {
					t.Fatal(err)
				}
			}},
			{"too new", "unsupported user database version 99", func() {
				write("CREATE TABLE settings (name TEXT); PRAGMA user_version = 99")
			}},
			{"another program's", "not a gonn user database", func() { write("CREATE TABLE mail (id INTEGER)") }},
		} {
			log.Reset()
			set := userdb.Open(dir)
			if err := os.RemoveAll(path); err != nil {
				t.Fatal(err)
			}
			test.prepare()
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			fails := func() {
				t.Helper()
				for _, borrow := range []func(context.Context, string) (*userdb.DB, error){set.Borrow, set.BorrowExisting} {
					if _, err := borrow(t.Context(), alice); err == nil || !strings.Contains(err.Error(), test.reason) ||
						errors.Is(err, userdb.ErrNoDatabase) {
						t.Fatalf("%s: borrow: %v; want %q", test.name, err, test.reason)
					}
				}
			}
			logged := func(want int) {
				t.Helper()
				if got := strings.Count(log.String(), "account="+alice); got != want {
					t.Fatalf("%s: %d lines; want %d:\n%s", test.name, got, want, log)
				}
			}
			fails()
			logged(1)
			time.Sleep(time.Minute - time.Second)
			fails()
			logged(1)
			time.Sleep(time.Second)
			fails()
			logged(2)
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
				t.Fatalf("%s: the file was changed: %v", test.name, err)
			}
			change(t, set, bob, `{"a": 1}`)
			closeSet(t, set)
		}
	})
}

// While one user's database is locked, another user writes.
func TestUsersDoNotWaitForEachOther(t *testing.T) {
	log := captureLog(t)
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		set := userdb.Open(dir)
		defer closeSet(t, set)
		change(t, set, alice, `{"a": 1}`)
		lock, err := sql.Open("sqlite", filepath.Join(dir, alice+".sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		lock.SetMaxOpenConns(1)
		if _, err := lock.Exec("BEGIN IMMEDIATE"); err != nil {
			t.Fatal(err)
		}

		db := borrow(t, set, alice)
		defer db.Return()
		blocked := make(chan error, 1)
		go func() { blocked <- db.ChangeSettings(t.Context(), changes(t, `{"a": 2}`)) }()
		change(t, set, bob, `{"b": 1}`)
		select {
		case err := <-blocked:
			t.Fatalf("alice did not wait for her lock: %v", err)
		default:
		}
		if err := <-blocked; err == nil {
			t.Fatal("alice wrote to a locked database")
		}
		if !strings.Contains(log.String(), "account="+alice) || strings.Contains(log.String(), bob) {
			t.Fatalf("log: %s; want alice's failure alone", log)
		}
		if _, err := lock.Exec("ROLLBACK"); err != nil {
			t.Fatal(err)
		}
		if got := settingsOf(t, db); got != `{"a":1}` {
			t.Fatalf("settings after the failure = %s", got)
		}
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		log.Reset()
		if err := db.ChangeSettings(canceled, changes(t, `{"a": 3}`)); !errors.Is(err, context.Canceled) {
			t.Fatalf("change after the request ended: %v", err)
		}
		if err := db.ChangeSettings(t.Context(), changes(t, `{"a": 4}`)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		if log.Len() > 0 {
			t.Fatalf("the end of a request was logged: %s", log)
		}
	})
}

// Users, removals and idle closing at the same time leave each change whole
// and every place free.
func TestConcurrentUse(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		set := userdb.Open(dir)
		var workers sync.WaitGroup
		for worker := range 8 {
			workers.Go(func() {
				for i := range 20 {
					account := []string{alice, bob}[(worker+i)%2]
					db, err := set.Borrow(t.Context(), account)
					if err != nil {
						t.Errorf("borrow: %v", err)
						return
					}
					err = db.ChangeSettings(t.Context(), map[string]json.RawMessage{"a": json.RawMessage("1")})
					if err != nil && !errors.Is(err, userdb.ErrNoDatabase) {
						t.Errorf("change: %v", err)
					}
					db.Return()
					switch {
					case worker == 0 && i%5 == 0:
						if err := set.Remove(account); err != nil {
							t.Errorf("remove: %v", err)
						}
					case i%7 == 0:
						time.Sleep(10 * time.Minute)
					}
				}
			})
		}
		workers.Wait()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		for _, name := range files(t, dir) {
			if name != alice+".sqlite" && name != bob+".sqlite" {
				t.Errorf("%s is left", name)
			}
		}
		// Every place is free again: 64 accounts fit without waiting.
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		for i := range 64 {
			db, err := set.Borrow(ctx, fmt.Sprintf("%032x", i))
			if err != nil {
				t.Fatalf("borrow database %d: %v", i, err)
			}
			defer db.Return()
		}
		closeSet(t, set)
	})
}

// After Close nobody can borrow, waiting callers give up, and a database
// still borrowed works until it is given back.
func TestClose(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		set := userdb.Open(dir)
		var borrowed []*userdb.DB
		for i := range 64 {
			borrowed = append(borrowed, borrow(t, set, fmt.Sprintf("%032x", i)))
		}
		waited := make(chan error, 1)
		go func() {
			_, err := set.Borrow(t.Context(), alice)
			waited <- err
		}()
		synctest.Wait()
		for _, db := range borrowed[1:] {
			defer db.Return()
		}
		closeSet(t, set)
		if err := <-waited; !errors.Is(err, userdb.ErrClosed) {
			t.Fatalf("waiting borrow: %v; want ErrClosed", err)
		}
		if _, err := set.Borrow(t.Context(), alice); !errors.Is(err, userdb.ErrClosed) {
			t.Fatalf("borrow: %v; want ErrClosed", err)
		}
		if err := borrowed[0].ChangeSettings(t.Context(), changes(t, `{"a": 1}`)); err != nil {
			t.Fatalf("change a borrowed database: %v", err)
		}
		borrowed[0].Return()
		if isOpen(t, dir, fmt.Sprintf("%032x", 0)) {
			t.Fatal("a database returned after Close is still open")
		}
	})
}

// captureLog sends the default logger to a buffer for the test, which must
// not run in parallel.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &log
}

// files are the names in dir, sorted.
func files(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

// isOpen reports whether an account's database is open: SQLite deletes the
// write-ahead log when the last connection closes.
func isOpen(t *testing.T, dir, account string) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(dir, account+".sqlite-wal"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

func borrow(t *testing.T, set *userdb.Set, account string) *userdb.DB {
	t.Helper()
	db, err := set.Borrow(t.Context(), account)
	if err != nil {
		t.Fatalf("borrow %s: %v", account, err)
	}
	return db
}

func changes(t *testing.T, text string) map[string]json.RawMessage {
	t.Helper()
	var values map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &values); err != nil {
		t.Fatal(err)
	}
	return values
}

func change(t *testing.T, set *userdb.Set, account, text string) {
	t.Helper()
	db := borrow(t, set, account)
	defer db.Return()
	if err := db.ChangeSettings(t.Context(), changes(t, text)); err != nil {
		t.Fatalf("change settings of %s: %v", account, err)
	}
}

func settings(t *testing.T, set *userdb.Set, account string) string {
	t.Helper()
	db := borrow(t, set, account)
	defer db.Return()
	return settingsOf(t, db)
}

func settingsOf(t *testing.T, db *userdb.DB) string {
	t.Helper()
	values, err := db.Settings(t.Context())
	if err != nil {
		t.Fatalf("read settings: %v", err)
	}
	text, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func closeSet(t *testing.T, set *userdb.Set) {
	t.Helper()
	if err := set.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}
