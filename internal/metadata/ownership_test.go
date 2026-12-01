package metadata

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gonn/internal/spool"
)

func TestOwnershipUpgradeFilingRollbackAndIndependentExpiry(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "version-seven.sqlite")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.ExecContext(ctx, initialSchema+availabilityMigration+expiryMigration+groupNumberMigration+`
PRAGMA user_version = 7;
INSERT INTO history (message_id, posted_at, posted_ns, arrived_at, arrived_ns)
VALUES ('<legacy@example.net>', 1740123000, 0, 1740123001, 0);
`); err != nil {
		_ = legacy.Close()
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	open := func() *Store {
		t.Helper()
		db, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return db
	}
	db := open()

	injection := time.Unix(1740123002, 123).UTC()
	deadline := injection.Add(30 * 24 * time.Hour)
	const owner = "fixture-account"
	const id = "<owned@example.net>"
	key := [32]byte{1, 2, 3}
	checkKey := func(id, owner string, at time.Time, want bool) {
		t.Helper()
		got, ok, err := db.OwnedPostKey(ctx, id, owner, at)
		if err != nil || ok != want || ok && got != key || !ok && got != ([32]byte{}) {
			t.Fatalf("unexpected ownership lookup for %s at %s (found %v, error %v)", id, at, ok, err)
		}
	}
	if known, err := db.Known(ctx, "<legacy@example.net>"); err != nil || !known {
		t.Fatalf("legacy history was lost: %v, %v", known, err)
	}
	checkKey("<legacy@example.net>", owner, injection, false)

	bufferID := [16]byte{1}
	token := spool.Token{BufferID: bufferID, Position: 100, Length: 40}
	entry := Article{
		History: History{MessageID: id, PostedAt: injection, ArrivedAt: injection},
		Body:    &BodyMetadata{Token: token, Newsgroups: []string{"local.one"}, FiledGroups: []string{"local.one"}},
	}
	owned := PostOwnership{AccountID: owner, Key: key, ExpiresAt: deadline}
	rollback := errors.New("fixture transaction failure")
	if err := db.Record(ctx, entry, "", func(f *Filing) error {
		if err := f.RecordOwner(entry.History, owned); err != nil {
			return err
		}
		return rollback
	}); !errors.Is(err, rollback) {
		t.Fatalf("filing callback returned %v", err)
	}
	checkKey(id, owner, injection, false)
	if known, err := db.Known(ctx, id); err != nil || known {
		t.Fatalf("rolled-back post entered history: %v, %v", known, err)
	}
	if err := db.Record(ctx, entry, "", func(f *Filing) error {
		return f.RecordOwner(entry.History, owned)
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = open()
	checkKey(id, owner, injection, true)
	checkKey(id, "different-account", injection, false)
	checkKey("<Owned@example.net>", owner, injection, false)

	var refs []BufferReference
	if err := db.VisitBufferReferences(ctx, bufferID, func(ref BufferReference) error {
		refs = append(refs, ref)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if n, err := db.ClearBodyReferences(ctx, refs); n != 1 || err != nil {
		t.Fatalf("clear body: %d, %v", n, err)
	}
	if n, err := db.PruneAbsentHistory(ctx, injection.Add(time.Second), 10); n != 2 || err != nil {
		t.Fatalf("prune history: %d, %v", n, err)
	}
	replacement := entry
	replacement.ArrivedAt = injection.Add(time.Minute)
	replacement.PostedAt = replacement.ArrivedAt
	if err := db.File(ctx, replacement, ""); !errors.Is(err, ErrKnown) {
		t.Fatalf("ordinary filing reused a still-owned Message-ID: %v", err)
	}
	other := PostOwnership{AccountID: "different-account", Key: [32]byte{4}, ExpiresAt: deadline}
	if err := db.Record(ctx, replacement, "", func(f *Filing) error {
		return f.RecordOwner(replacement.History, other)
	}); !errors.Is(err, ErrKnown) {
		t.Fatalf("filing reused a still-owned Message-ID: %v", err)
	}
	checkKey(id, "different-account", replacement.ArrivedAt, false)
	checkKey(id, owner, deadline.Add(-time.Nanosecond), true)
	checkKey(id, owner, deadline, false)
	if n, err := db.PruneOwnedPosts(ctx, deadline.Add(-time.Nanosecond), 10); n != 0 || err != nil {
		t.Fatalf("pruned ownership early: %d, %v", n, err)
	}
	if n, err := db.PruneOwnedPosts(ctx, deadline, 10); n != 1 || err != nil {
		t.Fatalf("prune expired ownership: %d, %v", n, err)
	}
	checkKey(id, owner, injection, false)
}
