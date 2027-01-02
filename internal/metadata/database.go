// Package metadata keeps the control messages that wait for review, the
// applied checkgroups, the creation times of groups, the counts of unknown
// groups and of the spam filter, and the journal of changes in SQLite. What gonn
// records about articles is in package articles.
package metadata

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	"modernc.org/sqlite"

	"github.com/isotopp/gonn/internal/disksync"
	"github.com/isotopp/gonn/internal/walsync"
)

// Filename is the name of a site's metadata store in its storage
// directory.
const Filename = "metadata.sqlite"

// readers is the number of connections for queries beside the writer. The
// tables are small and seldom asked, so it is fixed.
const readers = 4

// Store keeps the control messages that wait for review, the applied
// checkgroups, the creation times of groups, the counts of unknown groups and
// of the spam filter, and the journal of changes.
type Store struct {
	db     *sql.DB
	syncer *walsync.Syncer
	// path is the database file, for the messages of QuickCheck.
	path string
}

// Options change how the store writes. The zero value is the daemon's.
type Options struct {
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
// SQLite's own default of 1,000 pages, about 64 MiB. So only a sync round
// that stalls for long lets a commit checkpoint.
const DefaultCheckpointPages = 16000

// Open opens or initializes the SQLite metadata file at path with default
// Options.
func Open(ctx context.Context, path string) (*Store, error) {
	return OpenWithOptions(ctx, path, Options{})
}

// OpenWithOptions opens or initializes the SQLite metadata file at path. A
// file with an older schema is migrated, or refused with an *OldSchemaError if
// it still holds articles.
func OpenWithOptions(ctx context.Context, path string, options Options) (*Store, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	// Before SQLite opens the file, because that can change it.
	if version, err := storedVersion(path); err != nil {
		return nil, err
	} else if version > 0 && version < oldestSchema {
		return nil, &OldSchemaError{Path: path, Version: version}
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
	params.Add("_pragma", disksync.Synchronous)
	// Statement journals stay in memory instead of a temporary file, which
	// otherwise costs a write system call for every page changed.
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
	db.SetMaxOpenConns(readers + 2)
	db.SetMaxIdleConns(readers + 2)
	// Watch before the schema is written, so the first Sync covers it.
	syncer, err := walsync.Open(ctx, db, path, options.FileSync)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open metadata database %q: %w", path, err)
	}
	if err := openSchema(ctx, db, path); err != nil {
		_ = syncer.Close()
		_ = db.Close()
		if old := (*OldSchemaError)(nil); errors.As(err, &old) {
			return nil, err // It names the file itself.
		}
		return nil, fmt.Errorf("open metadata database %q: %w", path, err)
	}
	return &Store{db: db, path: path, syncer: syncer}, nil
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

// Close closes the database. It does not sync.
func (s *Store) Close() error {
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
