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

const schemaVersion = 8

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

const removeDeferredWithdrawalMigration = `
DROP TABLE IF EXISTS pending_withdrawals;
ALTER TABLE articles DROP COLUMN cancel_lock_present;
ALTER TABLE articles DROP COLUMN cancel_lock;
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
	// Savepoint and statement journals stay in memory instead of a temporary
	// file, which otherwise costs a write system call for every page changed.
	params.Add("_pragma", "temp_store(MEMORY)")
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
	case 3, 4, 5:
		if _, err := tx.ExecContext(ctx, groupNumberMigration); err != nil {
			return err
		}
		fallthrough
	case 6:
		if version >= 4 {
			if _, err := tx.ExecContext(ctx, removeDeferredWithdrawalMigration); err != nil {
				return err
			}
		}
		fallthrough
	case 7:
		if _, err := tx.ExecContext(ctx, ownershipMigration); err != nil {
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
