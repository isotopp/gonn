// Package metadata keeps article history and mutable spool metadata in SQLite.
package metadata

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

const schemaVersion = 6

const initialSchema = `
CREATE TABLE IF NOT EXISTS history (
	id          INTEGER PRIMARY KEY,
	message_id  TEXT NOT NULL COLLATE BINARY UNIQUE,
	posted_at   INTEGER NOT NULL,
	posted_ns   INTEGER NOT NULL,
	arrived_at  INTEGER NOT NULL,
	arrived_ns  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS articles (
	history_id       INTEGER PRIMARY KEY REFERENCES history (id) ON DELETE CASCADE,
	token_buffer     BLOB NOT NULL CHECK (length(token_buffer) = 16),
	token_position   INTEGER NOT NULL CHECK (token_position >= 0),
	token_length     INTEGER NOT NULL CHECK (token_length > 0),
	expires_at       INTEGER,
	from_cache       BLOB NOT NULL CHECK (length(from_cache) <= 512),
	date_cache       BLOB NOT NULL CHECK (length(date_cache) <= 512),
	subject_cache    BLOB NOT NULL CHECK (length(subject_cache) <= 512),
	newsgroups_cache BLOB NOT NULL CHECK (length(newsgroups_cache) <= 512)
);

CREATE TABLE IF NOT EXISTS article_groups (
	history_id  INTEGER NOT NULL REFERENCES articles (history_id) ON DELETE CASCADE,
	ordinal     INTEGER NOT NULL,
	name        TEXT NOT NULL COLLATE BINARY,
	filed       INTEGER NOT NULL CHECK (filed IN (0, 1)),
	PRIMARY KEY (history_id, ordinal),
	UNIQUE (history_id, name)
) WITHOUT ROWID;
`

const availabilityMigration = `
ALTER TABLE articles ADD COLUMN unavailable INTEGER NOT NULL DEFAULT 0 CHECK (unavailable IN (0, 1));
CREATE INDEX articles_by_buffer ON articles (token_buffer);
`

const expiryMigration = `
CREATE INDEX history_by_posting_date ON history (posted_at, posted_ns);
`

const withdrawalMigration = `
ALTER TABLE articles ADD COLUMN cancel_lock TEXT;
ALTER TABLE articles ADD COLUMN cancel_lock_present INTEGER NOT NULL DEFAULT 0 CHECK (cancel_lock_present IN (0, 1));
CREATE TABLE pending_withdrawals (
	request_id   TEXT PRIMARY KEY COLLATE BINARY,
	target_id    TEXT NOT NULL COLLATE BINARY,
	newsgroups   TEXT NOT NULL,
	cancel_key   TEXT NOT NULL,
	deadline     INTEGER NOT NULL,
	deadline_ns  INTEGER NOT NULL
) WITHOUT ROWID;
CREATE INDEX pending_withdrawals_by_target ON pending_withdrawals(target_id);
CREATE INDEX pending_withdrawals_by_deadline ON pending_withdrawals(deadline, deadline_ns);
`

const supersedesMigration = `
ALTER TABLE pending_withdrawals ADD COLUMN replacement BLOB;
ALTER TABLE pending_withdrawals ADD COLUMN source_peer TEXT NOT NULL DEFAULT '';
ALTER TABLE pending_withdrawals ADD COLUMN arrived INTEGER NOT NULL DEFAULT 0;
ALTER TABLE pending_withdrawals ADD COLUMN arrived_ns INTEGER NOT NULL DEFAULT 0;
ALTER TABLE pending_withdrawals ADD COLUMN filed_groups TEXT NOT NULL DEFAULT '';
ALTER TABLE pending_withdrawals ADD COLUMN destination TEXT NOT NULL DEFAULT '';
ALTER TABLE pending_withdrawals ADD COLUMN ready INTEGER NOT NULL DEFAULT 0 CHECK (ready IN (0, 1));
DROP INDEX pending_withdrawals_by_deadline;
CREATE INDEX pending_withdrawals_by_deadline ON pending_withdrawals(deadline, deadline_ns) WHERE ready = 0;
CREATE INDEX pending_withdrawals_ready ON pending_withdrawals(request_id) WHERE ready = 1;
`

// Store records history separately from mutable article metadata.
type Store struct {
	db *sql.DB
}

// Open opens or initializes the SQLite metadata file at path.
func Open(ctx context.Context, path string) (*Store, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}

	uri := url.URL{Scheme: "file", Path: path}
	params := uri.Query()
	params.Add("_pragma", "busy_timeout(5000)")
	params.Add("_pragma", "foreign_keys(ON)")
	params.Add("_pragma", "synchronous(NORMAL)")
	uri.RawQuery = params.Encode()
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	if err := openSchema(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open metadata database %q: %w", path, err)
	}
	return &Store{db: db}, nil
}

func openSchema(ctx context.Context, db *sql.DB) error {
	var mode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode = WAL").Scan(&mode); err != nil {
		return err
	}
	if mode != "wal" {
		return fmt.Errorf("could not enable WAL journal mode; SQLite reported %q", mode)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case 0:
		if _, err := tx.ExecContext(ctx, initialSchema); err != nil {
			return err
		}
		fallthrough
	case 1:
		if _, err := tx.ExecContext(ctx, availabilityMigration); err != nil {
			return err
		}
		fallthrough
	case 2:
		if _, err := tx.ExecContext(ctx, expiryMigration); err != nil {
			return err
		}
		fallthrough
	case 3:
		if _, err := tx.ExecContext(ctx, withdrawalMigration); err != nil {
			return err
		}
		fallthrough
	case 4:
		if _, err := tx.ExecContext(ctx, supersedesMigration); err != nil {
			return err
		}
		fallthrough
	case 5:
		if _, err := tx.ExecContext(ctx, groupNumberMigration); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
			return err
		}
	case schemaVersion:
	default:
		return fmt.Errorf("unsupported metadata schema version %d", version)
	}
	return tx.Commit()
}

// Close closes the metadata database.
func (s *Store) Close() error {
	return s.db.Close()
}
