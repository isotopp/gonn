package metadata

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"gonn/internal/spool"
)

func TestMigratesVersionOneBodyReferences(t *testing.T) {
	path := filepath.Join(t.TempDir(), "version-one.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	const messageID = "<original@fixture.example>"
	id := [16]byte{1, 2, 3}
	if _, err := db.ExecContext(ctx, initialSchema+"PRAGMA user_version = 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
INSERT INTO history (id, message_id, posted_at, posted_ns, arrived_at, arrived_ns)
VALUES (1, ?, 1740123000, 0, 1740123001, 0)`, messageID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
INSERT INTO articles (
	history_id, token_buffer, token_position, token_length, from_cache, date_cache, subject_cache, newsgroups_cache
) VALUES (1, ?, 128, 40, X'', X'', X'', X'')`, id[:]); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	token, err := store.Token(ctx, messageID)
	if err != nil || token != (spool.Token{BufferID: id, Position: 128, Length: 40}) {
		t.Fatalf("migrated locator = %+v, %v", token, err)
	}
	if err := store.MarkBufferUnavailable(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Token(ctx, messageID); !errors.Is(err, spool.ErrUnavailable) {
		t.Fatalf("drained migrated reference: %v", err)
	}
	article, err := store.Lookup(ctx, messageID)
	if err != nil || article.Body == nil || !article.Body.Unavailable || article.Body.Token != token {
		t.Fatalf("drain altered migrated article reference: %+v, %v", article, err)
	}
	if count, err := store.CountBufferReferences(ctx, id); count != 1 || err != nil {
		t.Fatalf("migrated buffer reference was lost: %d, %v", count, err)
	}
}
