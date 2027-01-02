package metadata

import (
	"context"
	"database/sql/driver"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/groups"
)

func pendingControl(kind, scope, id string, received time.Time) PendingControl {
	return PendingControl{Kind: kind, Scope: scope, MessageID: id, Received: received}
}

// One entry is pending per (kind, scope): a newer control for the same key
// replaces the older, and other kinds and scopes are separate entries. The
// list is in order of receipt, and a limit lists the oldest.
func TestPendingControlNewerReplacesOlder(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	at := time.Unix(1740123000, 0)
	put := func(control PendingControl) {
		t.Helper()
		if result, err := db.PutPendingControl(ctx, control, 10, DefaultMaxPendingCheckgroupsBytes); err != nil || result != PendingStored {
			t.Fatalf("put %+v = %v, %v", control, result, err)
		}
	}
	first := pendingControl("newgroup", "local.a", "<first@example.net>", at)
	removal := pendingControl("rmgroup", "local.a", "<removal@example.net>", at.Add(time.Second))
	other := pendingControl("newgroup", "local.b", "<other@example.net>", at.Add(2*time.Second))
	put(first)
	put(removal)
	put(other)
	replacement := pendingControl("newgroup", "local.a", "<replacement@example.net>", at.Add(3*time.Second))
	replacement.Moderated = true
	put(replacement)

	want := []PendingControl{removal, other, replacement}
	if listed, err := db.PendingControls(ctx, 0); err != nil || !reflect.DeepEqual(listed, want) {
		t.Fatalf("pending = %+v, %v; want %+v", listed, err, want)
	}
	if listed, err := db.PendingControls(ctx, 2); err != nil || !reflect.DeepEqual(listed, want[:2]) {
		t.Fatalf("first two pending = %+v, %v", listed, err)
	}
	if count, err := db.CountPendingControls(ctx); err != nil || count != 3 {
		t.Fatalf("count = %d, %v", count, err)
	}
	if _, found, err := db.PendingControl(ctx, first.MessageID); err != nil || found {
		t.Fatalf("replaced control still found: %v, %v", found, err)
	}
	if got, found, err := db.PendingControl(ctx, replacement.MessageID); err != nil || !found || got != replacement {
		t.Fatalf("lookup = %+v, %v, %v", got, found, err)
	}

	if deleted, err := db.DeletePendingControl(ctx, removal.MessageID); err != nil || !deleted {
		t.Fatalf("delete = %v, %v", deleted, err)
	}
	if deleted, err := db.DeletePendingControl(ctx, removal.MessageID); err != nil || deleted {
		t.Fatalf("second delete = %v, %v", deleted, err)
	}
	if listed, err := db.PendingControls(ctx, 0); err != nil || !reflect.DeepEqual(listed, want[1:]) {
		t.Fatalf("pending after delete = %+v, %v", listed, err)
	}
}

// Once limit entries are pending, a control for a new key is not stored,
// while a control replacing a pending entry still is. A Message-ID already
// pending is not stored again.
func TestPendingControlLimit(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	at := time.Unix(1740123000, 0)
	for i, want := range []PendingResult{PendingStored, PendingStored, PendingFull, PendingFull} {
		control := pendingControl("newgroup", fmt.Sprintf("local.g%d", i), fmt.Sprintf("<g%d@example.net>", i), at)
		if result, err := db.PutPendingControl(ctx, control, 2, DefaultMaxPendingCheckgroupsBytes); err != nil || result != want {
			t.Fatalf("put %d = %v, %v; want %v", i, result, err, want)
		}
	}
	replacement := pendingControl("newgroup", "local.g1", "<g1-again@example.net>", at.Add(time.Second))
	if result, err := db.PutPendingControl(ctx, replacement, 2, DefaultMaxPendingCheckgroupsBytes); err != nil || result != PendingStored {
		t.Fatalf("replacement while full = %v, %v", result, err)
	}
	duplicate := pendingControl("rmgroup", "local.g9", "<g0@example.net>", at)
	if result, err := db.PutPendingControl(ctx, duplicate, 10, DefaultMaxPendingCheckgroupsBytes); err != nil || result != PendingDuplicate {
		t.Fatalf("duplicate Message-ID = %v, %v", result, err)
	}
	want := []PendingControl{pendingControl("newgroup", "local.g0", "<g0@example.net>", at), replacement}
	if listed, err := db.PendingControls(ctx, 0); err != nil || !reflect.DeepEqual(listed, want) {
		t.Fatalf("pending = %+v, %v", listed, err)
	}
}

// Importing moves a list in one transaction, without the limit, and
// importing the same list again changes nothing.
func TestImportPendingControls(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	at := time.Unix(1740123000, 0)
	controls := []PendingControl{
		pendingControl("newgroup", "local.a", "<a@example.net>", at),
		pendingControl("rmgroup", "local.b", "<b@example.net>", at.Add(time.Nanosecond)),
		pendingControl("newgroup", "local.c", "<c@example.net>", at.Add(2*time.Nanosecond)),
	}
	for range 2 {
		if err := db.ImportPendingControls(ctx, controls); err != nil {
			t.Fatal(err)
		}
		if listed, err := db.PendingControls(ctx, 0); err != nil || !reflect.DeepEqual(listed, controls) {
			t.Fatalf("imported = %+v, %v", listed, err)
		}
	}
}

// A control costs one write statement, whether none, a hundred or five
// thousand are pending: no statement rewrites or reads back the list.
func TestPendingControlCostsOneWrite(t *testing.T) {
	ctx := t.Context()
	var writes atomic.Int64
	db, err := OpenWithOptions(ctx, filepath.Join(t.TempDir(), "metadata.sqlite"), Options{
		Connector: func(base driver.Connector) driver.Connector {
			return &countingConnector{Connector: base, writes: &writes}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	at := time.Unix(1740123000, 0)
	pending := 0
	for _, target := range []int{0, 100, 5000} {
		var fill []PendingControl
		for ; pending < target; pending++ {
			fill = append(fill, pendingControl("newgroup", fmt.Sprintf("local.fill%d", pending), fmt.Sprintf("<fill%d@example.net>", pending), at))
		}
		if len(fill) > 0 {
			if err := db.ImportPendingControls(ctx, fill); err != nil {
				t.Fatal(err)
			}
		}
		for _, control := range []PendingControl{
			pendingControl("newgroup", fmt.Sprintf("local.new%d", target), fmt.Sprintf("<new%d@example.net>", target), at),
			pendingControl("newgroup", fmt.Sprintf("local.new%d", target), fmt.Sprintf("<again%d@example.net>", target), at),
		} {
			before := writes.Load()
			if result, err := db.PutPendingControl(ctx, control, 10000, DefaultMaxPendingCheckgroupsBytes); err != nil || result != PendingStored {
				t.Fatalf("put with %d pending = %v, %v", pending, result, err)
			}
			if n := writes.Load() - before; n != 1 {
				t.Fatalf("a control with %d pending cost %d write statements, want 1", pending, n)
			}
		}
		pending++
	}
}

// countingConnector counts the statements executed for their effect,
// rather than queried for rows, on every connection of the pool.
type countingConnector struct {
	driver.Connector
	writes *atomic.Int64
}

func (c *countingConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &countingConn{Conn: conn, writes: c.writes}, nil
}

type countingConn struct {
	driver.Conn
	writes *atomic.Int64
}

func (c *countingConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.writes.Add(1)
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
}

func (c *countingConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}

func (c *countingConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	stmt, err := c.Conn.(driver.ConnPrepareContext).PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	return &countingStmt{Stmt: stmt, writes: c.writes}, nil
}

func (c *countingConn) BeginTx(ctx context.Context, options driver.TxOptions) (driver.Tx, error) {
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, options)
}

type countingStmt struct {
	driver.Stmt
	writes *atomic.Int64
}

func (s *countingStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	s.writes.Add(1)
	return s.Stmt.(driver.StmtExecContext).ExecContext(ctx, args)
}

func (s *countingStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	return s.Stmt.(driver.StmtQueryContext).QueryContext(ctx, args)
}

func checkgroupsControl(scope, id, serial string, posted time.Time, received time.Time) PendingControl {
	return PendingControl{Kind: "checkgroups", Scope: scope, MessageID: id, Received: received, Posted: posted, Sender: "admin@example.net",
		Checkgroups: &PendingCheckgroups{
			Serial: serial, Skipped: 2,
			Groups: []groups.Group{{Name: scope + ".a"}, {Name: scope + ".b", Moderated: true}},
		}}
}

// A checkgroups entry keeps its serial, Date, sender, skipped count and
// groups. The list leaves out the groups, which only the lookup returns.
func TestPendingCheckgroupsStored(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	control := checkgroupsControl("comp news", "<cg@example.net>", "", time.Unix(1740000000, 9), time.Unix(1740123000, 0))
	control.Checkgroups.Groups = nil
	if result, err := db.PutPendingControl(ctx, control, 10, DefaultMaxPendingCheckgroupsBytes); err != nil || result != PendingStored {
		t.Fatalf("put = %v, %v", result, err)
	}
	got, found, err := db.PendingControl(ctx, control.MessageID)
	if err != nil || !found || got.Checkgroups == nil || len(got.Checkgroups.Groups) != 0 {
		t.Fatalf("lookup = %+v, %v, %v", got, found, err)
	}
	got.Checkgroups.Groups = nil
	if !reflect.DeepEqual(got, control) {
		t.Fatalf("lookup = %+v, want %+v", got, control)
	}
	listed, err := db.PendingControls(ctx, 0)
	if err != nil || len(listed) != 1 || listed[0].Checkgroups == nil || listed[0].Checkgroups.Groups != nil {
		t.Fatalf("list = %+v, %v", listed, err)
	}
	if !reflect.DeepEqual(listed[0], control) {
		t.Fatalf("listed = %+v, want %+v", listed[0], control)
	}
}

// For one scope, a newer serial replaces the pending checkgroups, and an
// older or equal one is not stored. One without a serial never replaces
// one with a serial (RFC 5537 §5.2.3). Otherwise, when either lacks a
// serial, the newer Date wins and an equal or older Date is not stored. Other scopes are
// separate entries, and newgroup replacement is unchanged.
func TestPendingCheckgroupsSerialAndDate(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	day := time.Unix(1740000000, 0)
	at := time.Unix(1740123000, 0)
	n := 0
	put := func(scope, serial string, posted time.Time, want PendingResult) PendingControl {
		t.Helper()
		n++
		control := checkgroupsControl(scope, fmt.Sprintf("<cg%d@example.net>", n), serial, posted, at.Add(time.Duration(n)))
		if result, err := db.PutPendingControl(ctx, control, 10, DefaultMaxPendingCheckgroupsBytes); err != nil || result != want {
			t.Fatalf("put %s serial %q posted %v = %v, %v; want %v", scope, serial, posted, result, err, want)
		}
		return control
	}
	pendingFor := func(scope string) string {
		t.Helper()
		listed, err := db.PendingControls(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, control := range listed {
			if control.Kind == "checkgroups" && control.Scope == scope {
				return control.MessageID
			}
		}
		return ""
	}

	first := put("comp", "10", day, PendingStored)
	put("comp", "10", day.Add(time.Hour), PendingSuperseded) // equal serial, newer Date
	put("comp", "9", day.Add(time.Hour), PendingSuperseded)  // older serial
	if got := pendingFor("comp"); got != first.MessageID {
		t.Fatalf("pending for comp = %s, want %s", got, first.MessageID)
	}
	newer := put("comp", "11", day.Add(-time.Hour), PendingStored) // newer serial, older Date
	if got := pendingFor("comp"); got != newer.MessageID {
		t.Fatalf("pending for comp = %s, want %s", got, newer.MessageID)
	}
	// RFC 5537 §5.2.3: none replaces one with a serial, whatever its Date.
	put("comp", "", day.Add(-2*time.Hour), PendingSuperseded) // no serial, older Date
	put("comp", "", day.Add(time.Hour), PendingSuperseded)    // no serial, newer Date
	if got := pendingFor("comp"); got != newer.MessageID {
		t.Fatalf("pending for comp = %s, want %s", got, newer.MessageID)
	}

	unnumbered := put("unnumbered", "", day, PendingStored)
	put("unnumbered", "", day.Add(-time.Hour), PendingSuperseded) // no serial, older Date
	put("unnumbered", "", day, PendingSuperseded)                 // no serial, equal Date
	dated := put("unnumbered", "", day.Add(time.Hour), PendingStored)
	if got := pendingFor("unnumbered"); got != dated.MessageID || got == unnumbered.MessageID {
		t.Fatalf("pending for unnumbered = %s, want %s", got, dated.MessageID)
	}
	put("unnumbered", "1", day.Add(time.Hour), PendingSuperseded) // a serial against none: equal Date
	put("unnumbered", "1", day.Add(2*time.Hour), PendingStored)

	other := put("comp news", "1", day, PendingStored)
	if got := pendingFor("comp news"); got != other.MessageID {
		t.Fatalf("pending for comp news = %s", got)
	}
	if count, err := db.CountPendingControls(ctx); err != nil || count != 3 {
		t.Fatalf("count = %d, %v", count, err)
	}
	// newgroup entries are still replaced whatever their Date.
	if result, err := db.PutPendingControl(ctx, pendingControl("newgroup", "comp", "<ng1@example.net>", at), 10, DefaultMaxPendingCheckgroupsBytes); err != nil || result != PendingStored {
		t.Fatalf("newgroup = %v, %v", result, err)
	}
	if result, err := db.PutPendingControl(ctx, pendingControl("newgroup", "comp", "<ng2@example.net>", at.Add(-time.Hour)), 10, DefaultMaxPendingCheckgroupsBytes); err != nil || result != PendingStored {
		t.Fatalf("newgroup replacement = %v, %v", result, err)
	}
}

// sizedCheckgroups is a checkgroups for scope that counts size bytes: a group
// list of one name and its line end, the scope and a serial of one digit.
func sizedCheckgroups(scope, id string, serial int64, size int) PendingControl {
	control := checkgroupsControl(scope, id, strconv.FormatInt(serial, 10), time.Unix(1740000000, 0), time.Unix(1740123000, serial))
	control.Checkgroups.Groups = []groups.Group{{Name: scope + "." + strings.Repeat("x", size-2*len(scope)-3)}}
	return control
}

// The group lists of all pending checkgroups are stored in at most the
// cap PutPendingControl is given, here 64 KiB. A checkgroups that would pass it is not
// stored, as for a full list, even when it would replace an entry; a
// replacement counts only its own size in place of the old one.
func TestPendingCheckgroupsSizeCap(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const kib = 1 << 10
	put := func(control PendingControl, want PendingResult) {
		t.Helper()
		if result, err := db.PutPendingControl(ctx, control, 100, 64*kib); err != nil || result != want {
			t.Fatalf("put %s %s = %v, %v; want %v", control.Scope, control.MessageID, result, err, want)
		}
	}
	put(sizedCheckgroups("a", "<a1@example.net>", 1, 40*kib), PendingStored)
	put(sizedCheckgroups("b", "<b1@example.net>", 1, 30*kib), PendingSizeFull)
	put(sizedCheckgroups("b", "<b2@example.net>", 1, 20*kib), PendingStored)
	put(sizedCheckgroups("a", "<a2@example.net>", 2, 44*kib), PendingStored) // exactly at the cap
	put(sizedCheckgroups("a", "<a3@example.net>", 3, 44*kib+1), PendingSizeFull)
	put(sizedCheckgroups("a", "<a4@example.net>", 1, kib), PendingSuperseded) // older serial, fits
	put(sizedCheckgroups("c", "<c1@example.net>", 1, 5), PendingSizeFull)
	// What a stranger makes long instead of the list counts too.
	put(checkgroupsControl(strings.Repeat("d", kib), "<d1@example.net>", "1", time.Unix(1740000000, 0), time.Unix(1740123000, 1)), PendingSizeFull)
	put(checkgroupsControl("e", "<e1@example.net>", strings.Repeat("1", kib), time.Unix(1740000000, 0), time.Unix(1740123000, 1)), PendingSizeFull)
	put(pendingControl("newgroup", "local.a", "<ng@example.net>", time.Unix(1740123000, 0)), PendingStored)
	listed, err := db.PendingControls(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, control := range listed {
		ids = append(ids, control.MessageID)
	}
	if want := []string{"<ng@example.net>", "<b2@example.net>", "<a2@example.net>"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("pending = %v, want %v", ids, want)
	}
	// Room again after an entry is gone.
	if _, err := db.DeletePendingControl(ctx, "<b2@example.net>"); err != nil {
		t.Fatal(err)
	}
	put(sizedCheckgroups("c", "<c2@example.net>", 1, 20*kib), PendingStored)
}

// A pending newgroup keeps its sender, which becomes the creator of the
// group when it is approved.
func TestPendingNewgroupKeepsItsSender(t *testing.T) {
	ctx := t.Context()
	store := openTestStore(t)
	control := PendingControl{Kind: "newgroup", Scope: "local.review", MessageID: "<new@example.net>",
		Sender: "Hierarchy Admin <admin@example.net>", Received: time.Unix(1797000000, 0)}
	if result, err := store.PutPendingControl(ctx, control, 10, DefaultMaxPendingCheckgroupsBytes); err != nil || result != PendingStored {
		t.Fatalf("put = %v, %v", result, err)
	}
	got, found, err := store.PendingControl(ctx, control.MessageID)
	if err != nil || !found || got.Sender != control.Sender {
		t.Fatalf("pending newgroup = %+v, %v, %v; want sender %q", got, found, err, control.Sender)
	}
	listed, err := store.PendingControls(ctx, 0)
	if err != nil || len(listed) != 1 || listed[0].Sender != control.Sender {
		t.Fatalf("listed = %+v, %v", listed, err)
	}
}

// In a full list an entry goes only for one that yields less: first those that
// yield most, and of these the one that came last.
func TestAFullListMakesRoom(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	at := time.Unix(1740123000, 0)
	put := func(name string, yields, limit int, want PendingResult, list ...string) {
		t.Helper()
		at = at.Add(time.Second)
		control := pendingControl("newgroup", name, "<"+name+at.Format("-150405@")+"example.net>", at)
		control.Yields = yields
		if got, err := db.PutPendingControl(ctx, control, limit, DefaultMaxPendingCheckgroupsBytes); err != nil || got != want {
			t.Fatalf("put %s = %v, %v; want %v", name, got, err, want)
		}
		controls, err := db.PendingControls(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, control := range controls {
			names = append(names, control.Scope)
		}
		if !slices.Equal(names, list) {
			t.Fatalf("after %s the list is %q; want %q", name, names, list)
		}
	}
	put("far1", 2, 4, PendingStored, "far1")
	put("far2", 2, 4, PendingStored, "far1", "far2")
	put("near1", 1, 4, PendingStored, "near1", "far1", "far2")
	put("own1", 0, 4, PendingStored, "own1", "near1", "far1", "far2")
	put("far3", 2, 4, PendingFull, "own1", "near1", "far1", "far2")
	put("far1", 2, 4, PendingStored, "own1", "near1", "far2", "far1") // Still the first that came.
	put("near2", 1, 4, PendingMadeRoom, "own1", "near1", "near2", "far1")
	put("own2", 0, 4, PendingMadeRoom, "own1", "own2", "near1", "near2")
	put("near3", 1, 4, PendingFull, "own1", "own2", "near1", "near2")
	put("own3", 0, 2, PendingFull, "own1", "own2", "near1", "near2") // Two are not enough.
	put("own3", 0, 3, PendingMadeRoom, "own1", "own2", "own3")
	put("own4", 0, 3, PendingFull, "own1", "own2", "own3")
}

// A checkgroups that finds no room for its list takes that of those that yield more, in
// the same order. If all of them are not enough, nothing changes.
func TestACheckgroupsMakesSpace(t *testing.T) {
	ctx := t.Context()
	var count atomic.Int64
	db, err := OpenWithOptions(ctx, filepath.Join(t.TempDir(), "metadata.sqlite"),
		Options{Connector: func(c driver.Connector) driver.Connector { return &countingConnector{Connector: c, writes: &count} }})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	serial := int64(0)
	put := func(scope string, yields, size, limit int, want PendingResult, list string) {
		t.Helper()
		serial++
		control := sizedCheckgroups(scope, fmt.Sprintf("<%d@example.net>", serial), serial, size)
		control.Checkgroups.Serial, control.Yields = "1", yields
		control.Posted = control.Posted.Add(time.Duration(serial) * time.Second)
		before := count.Load()
		if got, err := db.PutPendingControl(ctx, control, limit, 1000); err != nil || got != want {
			t.Fatalf("put %s = %v, %v; want %v", scope, got, err, want)
		}
		if want == PendingSizeFull && count.Load() != before+1 { // The one that finds no room.
			t.Errorf("%s, which is not listed, took %d writes", scope, count.Load()-before)
		}
		controls, err := db.PendingControls(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, control := range controls {
			names = append(names, control.Scope)
		}
		if got := strings.Join(names, " "); got != list {
			t.Fatalf("after %s the list is %q; want %q", scope, got, list)
		}
	}
	put("far1", 2, 200, 9, PendingStored, "far1")
	put("near1", 1, 200, 9, PendingStored, "near1 far1")
	put("far2", 2, 200, 9, PendingStored, "near1 far1 far2")
	put("far3", 2, 200, 9, PendingStored, "near1 far1 far2 far3")
	put("far4", 2, 300, 9, PendingSizeFull, "near1 far1 far2 far3")
	put("own1", 0, 300, 9, PendingMadeSpace, "own1 near1 far1 far2")
	put("near2", 1, 501, 9, PendingSizeFull, "own1 near1 far1 far2") // Those of far1 and far2 are not enough.
	put("near2", 1, 500, 9, PendingMadeSpace, "own1 near1 near2")
	put("own2", 0, 701, 9, PendingSizeFull, "own1 near1 near2")
	put("own2", 0, 100, 3, PendingMadeSpace, "own1 own2 near1") // The list was full as well.
}

// Strangers can send any number of newgroups, so one that finds no place in a full
// list must not write.
func TestAFullListIsNotWritten(t *testing.T) {
	ctx := t.Context()
	var count atomic.Int64
	db, err := OpenWithOptions(ctx, filepath.Join(t.TempDir(), "metadata.sqlite"),
		Options{Connector: func(c driver.Connector) driver.Connector { return &countingConnector{Connector: c, writes: &count} }})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	at := time.Unix(1740123000, 0)
	put := func(name string, yields int, want PendingResult) (written int64) {
		t.Helper()
		control := pendingControl("newgroup", name, "<"+name+"@example.net>", at)
		control.Yields = yields
		before := count.Load()
		if got, err := db.PutPendingControl(ctx, control, 2, DefaultMaxPendingCheckgroupsBytes); err != nil || got != want {
			t.Fatalf("put %s = %v, %v; want %v", name, got, err, want)
		}
		return count.Load() - before
	}
	put("far1", 2, PendingStored)
	if put("far2", 2, PendingStored) == 0 {
		t.Error("a write is not counted")
	}
	if n := put("far3", 2, PendingFull); n != 0 {
		t.Errorf("a full list took %d writes", n)
	}
	put("near1", 1, PendingMadeRoom)
}

func TestDeleteYieldingNewgroups(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i, yields := range []int{0, 1, 2, 1} {
		control := pendingControl("newgroup", fmt.Sprintf("local.g%d", i), fmt.Sprintf("<g%d@example.net>", i), time.Unix(1740123000, 0))
		control.Yields = yields
		if _, err := db.PutPendingControl(ctx, control, 9, DefaultMaxPendingCheckgroupsBytes); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.DeleteYieldingNewgroups(ctx, []string{"local.g0", "local.g1", "local.g2", "local.none"}); err != nil {
		t.Fatal(err)
	}
	if names, err := db.PendingNewgroupNames(ctx); err != nil || !slices.Equal(names, []string{"local.g0", "local.g3"}) {
		t.Errorf("left are %q, %v", names, err)
	}
	if list, err := db.PendingNewgroups(ctx); err != nil || len(list) != 2 || list[1].Scope != "local.g3" || list[1].Yields != 1 {
		t.Errorf("left are %+v, %v", list, err)
	}
}
