package metadata

import (
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func appliedCheckgroups(t *testing.T, store *Store) []AppliedCheckgroups {
	t.Helper()
	applied, err := store.AppliedCheckgroups(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return applied
}

// A schema 13 database gains an empty table of applied serials, and a
// checkgroups pending since before can be applied.
func TestAppliedCheckgroupsUpgradeFromSchemaThirteen(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "version-thirteen.sqlite")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.ExecContext(ctx, initialSchema+availabilityMigration+expiryMigration+groupNumberMigration+
		ownershipMigration+metabufStateMigration+pendingControlMigration+checkgroupsMigration+groupCreationMigration+
		descriptionMigration+`
PRAGMA user_version = 13;
INSERT INTO pending_controls (kind, scope, message_id, received, serial, groups, groups_size)
VALUES ('checkgroups', 'comp', '<cg@example.net>', 1740123000000000006, '7', 'comp.a' || char(10), 7);
`); err != nil {
		_ = legacy.Close()
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var version int
	if err := store.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != 14 {
		t.Fatalf("user_version = %d, %v, want 14", version, err)
	}
	if got := appliedCheckgroups(t, store); len(got) != 0 {
		t.Fatalf("upgraded database has applied serials: %v", got)
	}
	if found, err := store.ApplyPendingCheckgroups(ctx, "<cg@example.net>"); err != nil || !found {
		t.Fatalf("apply = %v, %v", found, err)
	}
	if got, want := appliedCheckgroups(t, store), []AppliedCheckgroups{{Scope: "comp", Serial: "7"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("applied = %v, want %v", got, want)
	}
}

// Applying a pending checkgroups removes the entry and keeps its scope
// and serial, of any length, across a reopen (RFC 5537 §5.2.3). The next
// one applied for the scope replaces the serial; one without a serial
// leaves no trace, and so does dismissing one.
func TestApplyPendingCheckgroups(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "metadata.sqlite")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	at := time.Unix(1740123000, 0)
	put := func(scope, id, serial string) {
		t.Helper()
		result, err := store.PutPendingControl(ctx, checkgroupsControl(scope, id, serial, at, at), 10, DefaultMaxPendingCheckgroupsBytes)
		if err != nil || result != PendingStored {
			t.Fatalf("put %s = %v, %v", id, result, err)
		}
	}
	apply := func(id string, want bool) {
		t.Helper()
		if found, err := store.ApplyPendingCheckgroups(ctx, id); err != nil || found != want {
			t.Fatalf("apply %s = %v, %v; want %v", id, found, err, want)
		}
	}
	const huge = "123456789012345678901234567890"
	put("de", "<de@example.net>", huge)
	put("comp", "<comp5@example.net>", "5")
	put("news", "<news@example.net>", "")
	put("alt", "<alt@example.net>", "9")
	apply("<de@example.net>", true)
	apply("<comp5@example.net>", true)
	apply("<news@example.net>", true)
	apply("<comp5@example.net>", false)
	if found, err := store.DeletePendingControl(ctx, "<alt@example.net>"); err != nil || !found {
		t.Fatalf("dismiss = %v, %v", found, err)
	}
	if count, err := store.CountPendingControls(ctx); err != nil || count != 0 {
		t.Fatalf("pending after applying = %d, %v", count, err)
	}
	put("comp", "<comp10@example.net>", "10")
	apply("<comp10@example.net>", true)

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if store, err = Open(ctx, path); err != nil {
		t.Fatal(err)
	}
	want := []AppliedCheckgroups{{Scope: "comp", Serial: "10"}, {Scope: "de", Serial: huge}}
	if got := appliedCheckgroups(t, store); !reflect.DeepEqual(got, want) {
		t.Fatalf("applied = %v, want %v", got, want)
	}
	for scope, want := range map[string]string{"comp": "10", "de": huge, "news": "", "alt": "", "comp.lang": "", "COMP": ""} {
		if got, err := store.AppliedCheckgroupsSerial(ctx, scope); err != nil || got != want {
			t.Errorf("serial applied for %s = %q, %v; want %q", scope, got, err, want)
		}
	}
}

// Forgetting a serial returns it and leaves the other scopes alone, also
// across a reopen; a scope without one has nothing to forget.
func TestForgetAppliedCheckgroups(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "metadata.sqlite")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	at := time.Unix(1740123000, 0)
	for scope, id := range map[string]string{"comp": "<comp@example.net>", "comp.lang": "<lang@example.net>"} {
		if _, err := store.PutPendingControl(ctx, checkgroupsControl(scope, id, "99", at, at), 10, DefaultMaxPendingCheckgroupsBytes); err != nil {
			t.Fatal(err)
		}
		if _, err := store.ApplyPendingCheckgroups(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []string{"99", ""} {
		if got, err := store.ForgetAppliedCheckgroups(ctx, "comp"); err != nil || got != want {
			t.Fatalf("forget = %q, %v; want %q", got, err, want)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if store, err = Open(ctx, path); err != nil {
		t.Fatal(err)
	}
	if got, want := appliedCheckgroups(t, store), []AppliedCheckgroups{{Scope: "comp.lang", Serial: "99"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("applied = %v, want %v", got, want)
	}
}

// Only a pending checkgroups is applied this way; a newgroup stays.
func TestApplyPendingCheckgroupsLeavesOtherKinds(t *testing.T) {
	ctx := t.Context()
	store := openTestStore(t)
	control := PendingControl{Kind: "newgroup", Scope: "local.test", MessageID: "<ng@example.net>", Received: time.Unix(1740123000, 0)}
	if _, err := store.PutPendingControl(ctx, control, 10, DefaultMaxPendingCheckgroupsBytes); err != nil {
		t.Fatal(err)
	}
	if found, err := store.ApplyPendingCheckgroups(ctx, control.MessageID); err != nil || found {
		t.Fatalf("apply = %v, %v", found, err)
	}
	if _, found, err := store.PendingControl(ctx, control.MessageID); err != nil || !found {
		t.Fatalf("newgroup = %v, %v", found, err)
	}
}
