package metadata

import (
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gonn/internal/spool"
)

func TestGroupNumberMigrationUsesCompleteMembershipsInFilingOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "version-five.sqlite")
	ctx := t.Context()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Receipt and posting times differ from filing order across the two
	// buffers. The crosspost's header cache omits its second filed group.
	if _, err := db.ExecContext(ctx, initialSchema+availabilityMigration+expiryMigration+
		`
ALTER TABLE articles ADD COLUMN cancel_lock TEXT;
ALTER TABLE articles ADD COLUMN cancel_lock_present INTEGER NOT NULL DEFAULT 0;
CREATE TABLE pending_withdrawals (request_id TEXT PRIMARY KEY, target_id TEXT, replacement BLOB, ready INTEGER);
INSERT INTO pending_withdrawals VALUES
	('<old-cancel@example.net>', '<third@example.net>', NULL, 0),
	('<old-replacement@example.net>', '<first@example.net>', X'0102', 1);

PRAGMA user_version = 5;
INSERT INTO history (id, message_id, posted_at, posted_ns, arrived_at, arrived_ns) VALUES
	(1, '<first@example.net>', 1740123001, 0, 1740123001, 2),
	(2, '<crosspost@example.net>', 1740123000, 0, 1740123001, 1),
	(3, '<third@example.net>', 1740122999, 0, 1740123001, 2),
	(4, '<expired@example.net>', 1740122999, 0, 1740123001, 0),
	(5, '<history-only@example.net>', 1740123000, 0, 1740123001, 0);
INSERT INTO articles (
	history_id, token_buffer, token_position, token_length, from_cache, date_cache,
	subject_cache, newsgroups_cache, unavailable
) VALUES
	(1, X'11111111111111111111111111111111', 128, 40, X'', X'', X'', X'', 0),
	(2, X'33333333333333333333333333333333', 128, 40, X'', X'', X'', CAST('local.one' AS BLOB), 0),
	(3, X'11111111111111111111111111111111', 240, 40, X'', X'', X'', X'', 0),
	(4, X'22222222222222222222222222222222', 128, 40, X'', X'', X'', X'', 1);
INSERT INTO article_groups (history_id, ordinal, name, filed) VALUES
	(1, 0, 'local.one', 1), (2, 0, 'local.one', 1), (2, 1, 'local.ignored', 0),
	(2, 2, 'local.two', 1), (3, 0, 'local.two', 1), (4, 0, 'local.one', 1);
`); err != nil {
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

	var obsoleteTables int
	if err := store.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE name = 'pending_withdrawals'").Scan(&obsoleteTables); err != nil || obsoleteTables != 0 {
		t.Fatalf("legacy pending table count = %d, %v; want zero", obsoleteTables, err)
	}
	const crosspost = "<crosspost@example.net>"
	checkGroupArticles(t, store, "local.one", 1, 10, 10,
		GroupArticle{Number: 1, MessageID: "<first@example.net>"},
		GroupArticle{Number: 2, MessageID: crosspost})
	checkGroupArticles(t, store, "local.two", 1, 10, 10,
		GroupArticle{Number: 1, MessageID: crosspost},
		GroupArticle{Number: 2, MessageID: "<third@example.net>"})
	checkGroupArticles(t, store, "local.ignored", 1, 10, 10)

	history, err := store.Lookup(ctx, crosspost)
	if err != nil {
		t.Fatal(err)
	}
	history.MessageID = "<continued@example.net>"
	history.ArrivedAt = history.ArrivedAt.Add(-time.Minute)
	history.Body.Token = spool.Token{BufferID: [16]byte{1}, Position: 400, Length: 40}
	if err := store.File(ctx, history, ""); err != nil {
		t.Fatal(err)
	}
	filed, err := store.Lookup(ctx, history.MessageID)
	if err != nil || !filed.ArrivedAt.Equal(history.ArrivedAt) || !filed.PostedAt.Equal(history.PostedAt) {
		t.Fatalf("recorded receipt or posting time changed during filing: %+v, %v", filed, err)
	}
	checkGroupArticles(t, store, "local.one", 3, 3, 1, GroupArticle{Number: 3, MessageID: history.MessageID})
	checkGroupArticles(t, store, "local.two", 3, 3, 1, GroupArticle{Number: 3, MessageID: history.MessageID})
}

func TestGroupNumbersRollBackWithFiling(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	arrival := time.Unix(1740123000, 0)
	const group = "local.one"
	entry := Article{
		History: History{MessageID: "<rolled-back@example.net>", ArrivedAt: arrival, PostedAt: arrival},
		Body: &BodyMetadata{
			Token:       spool.Token{BufferID: [16]byte{1}, Position: 128, Length: 40},
			Newsgroups:  []string{group},
			FiledGroups: []string{group},
		},
	}
	rollback := errors.New("rollback fixture")
	err = store.Record(ctx, entry, "", func(*Filing) error { return rollback })
	if !errors.Is(err, rollback) {
		t.Fatalf("record returned %v, want %v", err, rollback)
	}
	checkGroupArticles(t, store, group, 1, 10, 10)
	entry.MessageID = "<committed@example.net>"
	if err := store.File(ctx, entry, ""); err != nil {
		t.Fatal(err)
	}
	checkGroupArticles(t, store, group, 1, 10, 10, GroupArticle{Number: 1, MessageID: entry.MessageID})
}

func checkGroupArticles(t *testing.T, store *Store, group string, first, last int64, limit int, want ...GroupArticle) {
	t.Helper()
	got, err := store.GroupArticles(t.Context(), group, first, last, limit)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("group %s articles %d-%d (limit %d) = %v, %v, want %v", group, first, last, limit, got, err, want)
	}
}

// PreviousGroupArticle finds the highest available article below a
// number, as LAST needs (RFC 3977 §6.1.3).
func TestPreviousGroupArticleSkipsUnavailable(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const group = "local.one"
	arrival := time.Unix(1740123000, 0)
	for i, id := range []string{"<one@example.net>", "<two@example.net>", "<three@example.net>"} {
		entry := Article{
			History: History{MessageID: id, ArrivedAt: arrival, PostedAt: arrival},
			Body: &BodyMetadata{
				Token:      spool.Token{BufferID: [16]byte{1}, Position: int64(128 * (i + 1)), Length: 40},
				Newsgroups: []string{group}, FiledGroups: []string{group},
			},
		}
		withdraw := func(*Filing) error { return nil }
		if i == 2 {
			withdraw = func(f *Filing) error { return f.Withdraw("<two@example.net>") }
		}
		if err := store.Record(ctx, entry, "", withdraw); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		before int64
		want   GroupArticle
		found  bool
	}{
		{4, GroupArticle{Number: 3, MessageID: "<three@example.net>"}, true},
		{3, GroupArticle{Number: 1, MessageID: "<one@example.net>"}, true},
		{2, GroupArticle{Number: 1, MessageID: "<one@example.net>"}, true},
		{1, GroupArticle{}, false},
	} {
		got, found, err := store.PreviousGroupArticle(ctx, group, test.before)
		if err != nil || found != test.found || got != test.want {
			t.Fatalf("previous before %d = %v, %v, %v; want %v, %v", test.before, got, found, err, test.want, test.found)
		}
	}
	if _, found, err := store.PreviousGroupArticle(ctx, "local.other", 10); err != nil || found {
		t.Fatalf("previous in another group = %v, %v", found, err)
	}
}
