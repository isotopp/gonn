package metadata

import (
	"reflect"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/groups"
)

// A pending newgroup keeps its description, 8-bit bytes and inner TABs
// unchanged, in the lookup and the list. A newer newgroup for the group
// replaces it, description and all.
func TestPendingNewgroupDescription(t *testing.T) {
	ctx := t.Context()
	store := openTestStore(t)
	control := PendingControl{Kind: "newgroup", Scope: "local.test", MessageID: "<ng@example.net>",
		Description: "Caf\xe9\tand \xff talk", Received: time.Unix(1740123000, 0)}
	if result, err := store.PutPendingControl(ctx, control, 10, DefaultMaxPendingCheckgroupsBytes); err != nil || result != PendingStored {
		t.Fatalf("put = %v, %v", result, err)
	}
	if got, found, err := store.PendingControl(ctx, control.MessageID); err != nil || !found || !reflect.DeepEqual(got, control) {
		t.Fatalf("lookup = %+v, %v, %v", got, found, err)
	}
	if listed, err := store.PendingControls(ctx, 0); err != nil || len(listed) != 1 || !reflect.DeepEqual(listed[0], control) {
		t.Fatalf("list = %+v, %v", listed, err)
	}
	newer := PendingControl{Kind: "newgroup", Scope: "local.test", MessageID: "<ng2@example.net>",
		Received: time.Unix(1740123001, 0)}
	if result, err := store.PutPendingControl(ctx, newer, 10, DefaultMaxPendingCheckgroupsBytes); err != nil || result != PendingStored {
		t.Fatalf("put newer = %v, %v", result, err)
	}
	if listed, err := store.PendingControls(ctx, 0); err != nil || len(listed) != 1 || !reflect.DeepEqual(listed[0], newer) {
		t.Fatalf("list after the newer = %+v, %v", listed, err)
	}
}

// A pending checkgroups keeps each group's description, with 8-bit
// bytes and inner TABs, and groups without one.
func TestPendingCheckgroupsDescriptions(t *testing.T) {
	ctx := t.Context()
	store := openTestStore(t)
	control := checkgroupsControl("comp", "<cg@example.net>", "1", time.Unix(1740000000, 0), time.Unix(1740123000, 0))
	control.Checkgroups.Groups = []groups.Group{
		{Name: "comp.a", Description: "The letter A."},
		{Name: "comp.b", Moderated: true, Description: "B\tis \xe9 moderated"},
		{Name: "comp.c"},
		{Name: "comp.d", Moderated: true},
	}
	if result, err := store.PutPendingControl(ctx, control, 10, DefaultMaxPendingCheckgroupsBytes); err != nil || result != PendingStored {
		t.Fatalf("put = %v, %v", result, err)
	}
	if got, found, err := store.PendingControl(ctx, control.MessageID); err != nil || !found || !reflect.DeepEqual(got, control) {
		t.Fatalf("lookup = %+v, %v, %v", got, found, err)
	}
}

// Serials of any length compare as decimal numbers, leading zeros
// aside (RFC 5537 §5.2.3).
func TestPendingCheckgroupsHugeSerials(t *testing.T) {
	ctx := t.Context()
	store := openTestStore(t)
	n := 0
	put := func(serial string, want PendingResult) {
		t.Helper()
		n++
		control := checkgroupsControl("comp", "<cg"+serial+"@example.net>", serial, time.Unix(1740000000, 0),
			time.Unix(1740123000, int64(n)))
		if result, err := store.PutPendingControl(ctx, control, 10, DefaultMaxPendingCheckgroupsBytes); err != nil || result != want {
			t.Fatalf("put serial %q = %v, %v; want %v", serial, result, err, want)
		}
	}
	put("18446744073709551616", PendingStored)       // 2^64
	put("9999999999999999999", PendingSuperseded)    // fewer digits
	put("18446744073709551615", PendingSuperseded)   // same length, smaller
	put("0018446744073709551616", PendingSuperseded) // equal, with leading zeros
	put("0018446744073709551617", PendingStored)     // larger, with leading zeros
	put("100000000000000000000000000000000000000000", PendingStored)
	listed, err := store.PendingControls(ctx, 0)
	if err != nil || len(listed) != 1 || listed[0].Checkgroups.Serial != "100000000000000000000000000000000000000000" {
		t.Fatalf("pending = %+v, %v", listed, err)
	}
}
