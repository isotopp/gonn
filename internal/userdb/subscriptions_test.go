package userdb_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/isotopp/gonn/internal/userdb"
)

// The list of groups keeps its order over a restart, and a new list replaces
// all of the old one.
func TestSubscriptionsKeepTheirOrder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	set := userdb.Open(dir)
	db := borrow(t, set, alice)
	empty := subscriptions(t, db)
	if len(empty.Groups) != 0 || empty.Version == "" {
		t.Fatalf("a new account's list = %+v", empty)
	}
	first := subscribe(t, db, empty.Version, "c", "a", "b")
	second := subscribe(t, db, first.Version, "b", "d", "c")
	db.Return()
	closeSet(t, set)

	set = userdb.Open(dir)
	defer closeSet(t, set)
	db = borrow(t, set, alice)
	defer db.Return()
	got := subscriptions(t, db)
	if !slices.Equal(got.Groups, []string{"b", "d", "c"}) || got.Version != second.Version {
		t.Fatalf("after a restart: %+v; want %+v", got, second)
	}
	if none := subscribe(t, db, got.Version); none.Version != empty.Version {
		t.Fatalf("version of the empty list = %q, then %q", empty.Version, none.Version)
	}
}

// A list based on one that another device has replaced since is refused, and
// the answer is the present list. The order alone makes a new version.
// Sending a list again after a lost answer is no conflict.
func TestSubscriptionsOfTwoDevices(t *testing.T) {
	t.Parallel()
	set := userdb.Open(t.TempDir())
	defer closeSet(t, set)
	phone, desk := borrow(t, set, alice), borrow(t, set, alice)
	defer phone.Return()
	defer desk.Return()
	base := subscribe(t, desk, subscriptions(t, desk).Version, "a", "b")
	moved := subscribe(t, phone, base.Version, "b", "a")

	got, err := desk.Subscribe(t.Context(), []string{"a", "b", "c"}, base.Version)
	if !errors.Is(err, userdb.ErrSubscriptionsChanged) {
		t.Fatalf("a list based on an old one: %v; want ErrSubscriptionsChanged", err)
	}
	if !slices.Equal(got.Groups, []string{"b", "a"}) || got.Version != moved.Version {
		t.Fatalf("with the refusal came %+v; want the present list %+v", got, moved)
	}
	if again := subscribe(t, phone, base.Version, "b", "a"); again.Version != moved.Version {
		t.Fatalf("the same list again has version %q; want %q", again.Version, moved.Version)
	}
	subscribe(t, desk, got.Version, "b", "a", "c")
}

// A list with a group twice, or with too many, changes nothing.
func TestSubscriptionsAreLimited(t *testing.T) {
	t.Parallel()
	set := userdb.Open(t.TempDir())
	defer closeSet(t, set)
	db := borrow(t, set, alice)
	defer db.Return()
	var names []string
	for i := range userdb.MaxSubscriptions {
		names = append(names, fmt.Sprint("group.", i))
	}
	full := subscribe(t, db, subscriptions(t, db).Version, names...)
	for name, groups := range map[string][]string{"too many": append(names, "more"), "twice": {"a", "b", "a"}} {
		if _, err := db.Subscribe(t.Context(), groups, full.Version); !errors.Is(err, userdb.ErrInvalidSubscriptions) {
			t.Errorf("%s: %v; want ErrInvalidSubscriptions", name, err)
		}
	}
	if got := subscriptions(t, db); !slices.Equal(got.Groups, names) {
		t.Fatalf("after refused lists there are %d groups; want %d", len(got.Groups), len(names))
	}
}

func subscriptions(t *testing.T, db *userdb.DB) userdb.Subscriptions {
	t.Helper()
	list, err := db.Subscriptions(t.Context())
	if err != nil {
		t.Fatalf("read subscriptions: %v", err)
	}
	return list
}

func subscribe(t *testing.T, db *userdb.DB, version string, groups ...string) userdb.Subscriptions {
	t.Helper()
	list, err := db.Subscribe(t.Context(), groups, version)
	if err != nil {
		t.Fatalf("subscribe to %d groups: %v", len(groups), err)
	}
	if !slices.Equal(list.Groups, groups) {
		t.Fatalf("subscribed to %q; want %q", list.Groups, groups)
	}
	return list
}
