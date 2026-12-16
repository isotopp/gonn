// Package metadata keeps article history and mutable spool metadata in SQLite.
package metadata

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	"modernc.org/sqlite"

	"gonn/internal/articles"
	"gonn/internal/disksync"
	"gonn/internal/sqlbatch"
	"gonn/internal/walsync"
)

const schemaVersion = 14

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
	db         *sql.DB
	filings    *sqlbatch.Batcher[*recordRequest]
	statements statementCache
	syncer     *walsync.Syncer
	// path is the database file, for the messages of QuickCheck.
	path string
}

// Options size the connection pool and the filing batches.
type Options struct {
	// Readers is the number of connections available for queries while a
	// batch of filings holds the write connection. Zero selects 4.
	Readers int
	// BatchSize limits how many concurrent filings share one transaction.
	// Zero selects sqlbatch.DefaultSize.
	BatchSize int
	// FileSync, if set, replaces the system call with which Sync flushes a
	// file, so tests can count and fail syncs.
	FileSync func(*os.File) error
	// Connector, if set, wraps the connector the database opens through,
	// so tests can fail writes.
	Connector func(driver.Connector) driver.Connector
	// CheckpointPages is the size of the log, in pages, at which a commit
	// checkpoints because Sync has not. Zero selects DefaultCheckpointPages.
	CheckpointPages int
}

// DefaultCheckpointPages is Options.CheckpointPages when zero: 16 times
// SQLite's own default of 1,000 pages, about 64 MiB. A relay at full load
// writes about 1,100 pages a second, so only a sync round that stalls for
// many seconds lets a commit checkpoint.
const DefaultCheckpointPages = 16000

// Open opens or initializes the SQLite metadata file at path with default
// Options.
func Open(ctx context.Context, path string) (*Store, error) {
	return OpenWithOptions(ctx, path, Options{})
}

// OpenWithOptions opens or initializes the SQLite metadata file at path.
func OpenWithOptions(ctx context.Context, path string, options Options) (*Store, error) {
	if options.Readers <= 0 {
		options.Readers = 4
	}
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
	params.Add("_pragma", disksync.Synchronous)
	// Savepoint and statement journals stay in memory instead of a temporary
	// file, which otherwise costs a write system call for every page changed.
	params.Add("_pragma", "temp_store(MEMORY)")
	if options.CheckpointPages <= 0 {
		options.CheckpointPages = DefaultCheckpointPages
	}
	walsync.AddPragmas(params, options.CheckpointPages)
	uri.RawQuery = params.Encode()
	db, err := openDB(uri.String(), options.Connector)
	if err != nil {
		return nil, err
	}
	// The readers, the writer, and the Syncer's own connection.
	db.SetMaxOpenConns(options.Readers + 2)
	db.SetMaxIdleConns(options.Readers + 2)
	// Watch before the schema is written, so the first Sync covers it.
	syncer, err := walsync.Open(ctx, db, path, options.FileSync)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open metadata database %q: %w", path, err)
	}
	if err := openSchema(ctx, db); err != nil {
		_ = syncer.Close()
		_ = db.Close()
		return nil, fmt.Errorf("open metadata database %q: %w", path, err)
	}
	store := &Store{db: db, path: path, statements: statementCache{db: db}, syncer: syncer}
	store.filings = sqlbatch.New(options.BatchSize, store.recordBatch)
	return store, nil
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
		fallthrough
	case 8:
		if _, err := tx.ExecContext(ctx, metabufStateMigration); err != nil {
			return err
		}
		fallthrough
	case 9:
		if _, err := tx.ExecContext(ctx, pendingControlMigration); err != nil {
			return err
		}
		fallthrough
	case 10:
		if _, err := tx.ExecContext(ctx, checkgroupsMigration); err != nil {
			return err
		}
		fallthrough
	case 11:
		if _, err := tx.ExecContext(ctx, groupCreationMigration); err != nil {
			return err
		}
		fallthrough
	case 12:
		if _, err := tx.ExecContext(ctx, descriptionMigration); err != nil {
			return err
		}
		fallthrough
	case 13:
		if _, err := tx.ExecContext(ctx, appliedCheckgroupsMigration); err != nil {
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

// FilingStats reports the batched filing writer's work since Open.
func (s *Store) FilingStats() articles.FilingStats {
	return articles.FilingStats(s.filings.Stats())
}

// Sync makes every transaction committed before the call durable. Commits
// do not wait for it. It syncs no file when nothing was committed since the
// last successful Sync, and after a failed sync it returns that failure
// again.
func (s *Store) Sync(ctx context.Context) error {
	return s.syncer.Sync(ctx)
}

// Changed reports whether anything was committed since the last successful
// Sync.
func (s *Store) Changed() bool {
	return s.syncer.Changed()
}

// CheckpointPending reports whether the last Sync could not copy the whole
// log into the database, because a reader held it back. The next Sync
// tries again, even if nothing was committed meanwhile.
func (s *Store) CheckpointPending() bool {
	return s.syncer.CheckpointPending()
}

// SyncStats reports the database syncs since Open.
func (s *Store) SyncStats() walsync.Stats {
	return s.syncer.Stats()
}

// Close finishes the filing batch in progress and closes the database. It
// does not sync.
func (s *Store) Close() error {
	s.filings.Close()
	s.statements.close()
	_ = s.syncer.Close()
	return s.db.Close()
}

// openDB opens the database at uri, through wrap's connector if wrap is set.
func openDB(uri string, wrap func(driver.Connector) driver.Connector) (*sql.DB, error) {
	if wrap == nil {
		return sql.Open("sqlite", uri)
	}
	connector, err := sqlite.NewConnector(uri)
	if err != nil {
		return nil, err
	}
	return sql.OpenDB(wrap(connector)), nil
}
