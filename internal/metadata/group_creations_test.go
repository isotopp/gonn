package metadata

import (
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(t.Context(), filepath.Join(t.TempDir(), "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func groupCreations(t *testing.T, store *Store) []GroupCreation {
	t.Helper()
	creations, err := store.GroupCreations(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return creations
}

// A schema 11 database gains an empty table of creation times. The start
// that migrates it then times every carried group at that start, with the
// creator gonn (forced upgrade, US-02).
func TestGroupCreationsUpgradeFromSchemaEleven(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "version-eleven.sqlite")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.ExecContext(ctx, initialSchema+availabilityMigration+expiryMigration+groupNumberMigration+
		ownershipMigration+metabufStateMigration+pendingControlMigration+checkgroupsMigration+
		"PRAGMA user_version = 11;"); err != nil {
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
	if err := store.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != schemaVersion {
		t.Fatalf("user_version = %d, %v, want %d", version, err, schemaVersion)
	}
	if got := groupCreations(t, store); len(got) != 0 {
		t.Fatalf("upgraded database has creation times: %v", got)
	}

	upgraded := time.Unix(1797000000, 123)
	if err := store.ReconcileGroupCreations(ctx, []string{"local.b", "local.a"}, CreatorGonn, upgraded); err != nil {
		t.Fatal(err)
	}
	want := []GroupCreation{
		{Name: "local.a", Created: upgraded, Creator: CreatorGonn},
		{Name: "local.b", Created: upgraded, Creator: CreatorGonn},
	}
	if got := groupCreations(t, store); !reflect.DeepEqual(got, want) {
		t.Fatalf("creations after the upgrade = %v, want %v", got, want)
	}
}

// Adding a group records its time and creator; removing it deletes the
// row; adding it again records the new time and creator.
func TestGroupCreationsAddRemoveReAdd(t *testing.T) {
	ctx := t.Context()
	store := openTestStore(t)
	first := time.Unix(1797000000, 0)
	if err := store.RecordGroupChanges(ctx, []string{"local.a", "local.b"}, nil, CreatorOperator, first); err != nil {
		t.Fatal(err)
	}
	want := []GroupCreation{
		{Name: "local.a", Created: first, Creator: CreatorOperator},
		{Name: "local.b", Created: first, Creator: CreatorOperator},
	}
	if got := groupCreations(t, store); !reflect.DeepEqual(got, want) {
		t.Fatalf("after add = %v, want %v", got, want)
	}

	if err := store.RecordGroupChanges(ctx, nil, []string{"local.a"}, CreatorOperator, first.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	want = want[1:]
	if got := groupCreations(t, store); !reflect.DeepEqual(got, want) {
		t.Fatalf("after remove = %v, want %v", got, want)
	}

	again := first.Add(2 * time.Hour)
	sender := "Hierarchy Admin <admin@example.net>"
	if err := store.RecordGroupChanges(ctx, []string{"local.a"}, nil, sender, again); err != nil {
		t.Fatal(err)
	}
	want = []GroupCreation{
		{Name: "local.a", Created: again, Creator: sender},
		{Name: "local.b", Created: first, Creator: CreatorOperator},
	}
	if got := groupCreations(t, store); !reflect.DeepEqual(got, want) {
		t.Fatalf("after re-add = %v, want %v", got, want)
	}
}

// Reconciling with the carried groups keeps the rows of groups that stay,
// times the groups new to the list with the creator given, and deletes
// the rows of groups no longer carried.
func TestReconcileGroupCreationsKeepsGroupsThatStay(t *testing.T) {
	ctx := t.Context()
	store := openTestStore(t)
	first := time.Unix(1797000000, 0)
	if err := store.RecordGroupChanges(ctx, []string{"local.kept", "local.gone"}, nil, "Admin <a@example.net>", first); err != nil {
		t.Fatal(err)
	}
	later := first.Add(time.Hour)
	if err := store.ReconcileGroupCreations(ctx, []string{"local.new", "local.kept"}, CreatorOperator, later); err != nil {
		t.Fatal(err)
	}
	want := []GroupCreation{
		{Name: "local.kept", Created: first, Creator: "Admin <a@example.net>"},
		{Name: "local.new", Created: later, Creator: CreatorOperator},
	}
	if got := groupCreations(t, store); !reflect.DeepEqual(got, want) {
		t.Fatalf("after reconcile = %v, want %v", got, want)
	}
	if err := store.ReconcileGroupCreations(ctx, nil, CreatorOperator, later); err != nil {
		t.Fatal(err)
	}
	if got := groupCreations(t, store); len(got) != 0 {
		t.Fatalf("an empty catalogue kept creation times: %v", got)
	}
}
