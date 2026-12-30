package metadata

import (
	"database/sql"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// checkTotals compares pending_totals with the list.
func checkTotals(t *testing.T, store *Store) {
	t.Helper()
	const each = "SELECT coalesce(group_concat(yields || ': ' || entries || ' with ' || bytes, ', '), '') FROM "
	var kept, counted string
	if err := store.db.QueryRowContext(t.Context(), each+"(SELECT * FROM pending_totals WHERE entries <> 0 OR bytes <> 0 ORDER BY yields)").Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRowContext(t.Context(), each+`(SELECT yields, count(*) AS entries, sum(groups_size) AS bytes
FROM pending_controls GROUP BY yields ORDER BY yields)`).Scan(&counted); err != nil {
		t.Fatal(err)
	}
	if kept != counted {
		t.Fatalf("the totals are %q, and the list has %q", kept, counted)
	}
}

// The totals of the review list follow every way to change it, and are there after a
// start.
func TestTheTotalsFollowTheList(t *testing.T) {
	path := filepath.Join(t.TempDir(), Filename)
	store, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	random := rand.New(rand.NewPCG(1, 16))
	at := time.Unix(1740000000, 0)
	for i := range 400 {
		scope := fmt.Sprintf("h%d", random.IntN(12))
		control := pendingControl("newgroup", scope, fmt.Sprintf("<%d@example.net>", i), at)
		if random.IntN(2) == 0 {
			control = sizedCheckgroups(scope, control.MessageID, int64(random.IntN(50)), 20+random.IntN(100))
		}
		control.Yields = random.IntN(4)
		id := fmt.Sprintf("<%d@example.net>", i-random.IntN(10))
		switch random.IntN(12) {
		case 0:
			_, err = store.DeletePendingControl(t.Context(), id)
		case 1:
			err = store.DeletePendingControls(t.Context(), []string{id, control.MessageID})
		case 2:
			err = store.DeleteYieldingNewgroups(t.Context(), []string{scope})
		case 3:
			err = store.RenewYields(t.Context(), func(PendingControl) int { return random.IntN(4) })
		case 4:
			err = store.ImportPendingControls(t.Context(), []PendingControl{control})
		case 5:
			err = store.RecordAppliedControl(t.Context(), AppliedControl{Scope: scope}, nil, []string{id})
		case 6:
			if err = store.Close(); err == nil {
				store, err = Open(t.Context(), path)
			}
		default:
			_, err = store.PutPendingControl(t.Context(), control, 10, 500)
		}
		if err != nil {
			t.Fatal(err)
		}
		checkTotals(t, store)
	}
}

// A list that waits in a file from v0.10.0 counts from the first start on.
func TestAListFromVersion20KeepsItsLimits(t *testing.T) {
	path := filepath.Join(t.TempDir(), Filename)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	const insert = "INSERT INTO pending_controls (kind, scope, message_id, received, groups, groups_size, yields) VALUES "
	if _, err := db.ExecContext(t.Context(), strings.TrimSuffix(schema, addPendingTotals+addJournalKinds)+
		insert+"('checkgroups', 'a', '<a@example.net>', 1, 'a.b', 300, 3);"+
		insert+"('checkgroups', 'b', '<b@example.net>', 2, 'b.b', 150, 1);"+
		insert+"('newgroup', 'c.a', '<c@example.net>', 3, NULL, 0, 3);"+
		"PRAGMA user_version = 20"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	checkTotals(t, store)
	if n, err := store.CountPendingControls(t.Context()); err != nil || n != 3 {
		t.Fatalf("%d wait, %v", n, err)
	}
	put := func(control PendingControl, yields int, want PendingResult) {
		t.Helper()
		control.Yields = yields
		if got, err := store.PutPendingControl(t.Context(), control, 3, 500); err != nil || got != want {
			t.Fatalf("%s: %v, %v; want %v", control.MessageID, got, err, want)
		}
	}
	at := time.Unix(1740000000, 0)
	put(sizedCheckgroups("d", "<d@example.net>", 1, 400), 1, PendingSizeFull)
	put(pendingControl("newgroup", "e.a", "<e@example.net>", at), 3, PendingFull)
	put(sizedCheckgroups("f", "<f@example.net>", 1, 200), 1, PendingMadeSpace)
	put(pendingControl("newgroup", "g.a", "<g@example.net>", at), 1, PendingMadeRoom)
	put(pendingControl("newgroup", "h.a", "<h@example.net>", at), 1, PendingFull)
	checkTotals(t, store)
}
