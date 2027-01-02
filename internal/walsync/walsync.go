// Package walsync makes the commits of a SQLite database durable on demand.
//
// The databases run in WAL mode with synchronous=NORMAL, so a commit is a
// write to the "-wal" file that does not wait for the disk. A Syncer flushes
// that file with the same system call as the cycbuffs use, which makes every
// commit before the call durable. A checkpoint alone would not do: it syncs
// the log only when it can copy frames into the database, and a reader that
// holds an old snapshot can stop it from copying any.
//
// After the log sync, Sync runs a PASSIVE checkpoint on its own connection,
// so the commits themselves never checkpoint. The databases set
// wal_autocheckpoint far above what a sync interval writes (AddPragmas), so
// a commit checkpoints only when Sync has not kept up, which bounds the
// log. On macOS a checkpoint flushes with F_FULLFSYNC (checkpoint_fullfsync),
// and on the commit path that would stall every filing behind it.
//
// A Syncer watches PRAGMA data_version on a connection of its own, which never
// writes, to learn whether another connection has committed since the last
// sync. An idle database is therefore never synced.
package walsync

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/isotopp/gonn/internal/disksync"
	"github.com/isotopp/gonn/internal/latency"
)

// AddPragmas adds the sync settings to the _pragma parameters of a database
// URI. A commit checkpoints only once the log holds checkpointPages pages,
// which should be far more than one sync interval writes: Sync checkpoints
// before that. On macOS SQLite's own syncs use F_FULLFSYNC, as the cycbuffs
// and a Syncer do.
func AddPragmas(params url.Values, checkpointPages int) {
	params.Add("_pragma", fmt.Sprintf("wal_autocheckpoint(%d)", checkpointPages))
	if runtime.GOOS == "darwin" {
		params.Add("_pragma", "fullfsync(ON)")
		params.Add("_pragma", "checkpoint_fullfsync(ON)")
	}
}

// Syncer syncs one database's write-ahead log.
type Syncer struct {
	conn     *sql.Conn
	wal, dir string
	fileSync func(*os.File) error
	dirSync  func(*os.File) error

	// Serialize syncs and guard the fields below.
	mu sync.Mutex
	// synced is the data version the last successful sync covered.
	synced int64
	// log is the "-wal" file the last successful sync flushed. A new file
	// also needs its directory entry synced.
	log     os.FileInfo
	failure error
	// pending is set while the last checkpoint could not copy the whole
	// log, because a reader's snapshot held it back.
	pending atomic.Bool

	fullFsync, checkpointFullFsync bool

	syncs, syncNanos atomic.Int64
	durations        latency.Histogram
}

// Open starts watching the database at path through a connection of its own
// from db, which it holds until Close. Commits made after Open count as
// changes, so call it before the schema is written. fileSync, if not nil,
// replaces the system call that flushes a file, so tests can count and fail
// syncs.
func Open(ctx context.Context, db *sql.DB, path string, fileSync func(*os.File) error) (*Syncer, error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	s := &Syncer{
		conn: conn, wal: path + "-wal", dir: filepath.Dir(path),
		fileSync: disksync.Data, dirSync: disksync.File,
	}
	if fileSync != nil {
		s.fileSync, s.dirSync = fileSync, fileSync
	}
	if err := s.readSettings(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return s, nil
}

func (s *Syncer) readSettings(ctx context.Context) (err error) {
	if s.synced, err = s.dataVersion(ctx); err != nil {
		return err
	}
	if err := s.conn.QueryRowContext(ctx, "PRAGMA fullfsync").Scan(&s.fullFsync); err != nil {
		return err
	}
	return s.conn.QueryRowContext(ctx, "PRAGMA checkpoint_fullfsync").Scan(&s.checkpointFullFsync)
}

// dataVersion changes whenever another connection commits.
func (s *Syncer) dataVersion(ctx context.Context) (int64, error) {
	var version int64
	err := s.conn.QueryRowContext(ctx, "PRAGMA data_version").Scan(&version)
	return version, err
}

// Changed reports whether anything was committed since the last successful
// Sync. It reports true after a failed sync, and when it cannot tell.
func (s *Syncer) Changed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failure != nil {
		return true
	}
	version, err := s.dataVersion(context.Background())
	return err != nil || version != s.synced
}

// CheckpointPending reports whether the last checkpoint left part of the log
// uncopied, because a reader's snapshot held it back. The next Sync tries
// again, even without new commits.
func (s *Syncer) CheckpointPending() bool {
	return s.pending.Load()
}

// Sync makes every transaction committed before the call durable, then
// checkpoints. It syncs no file if nothing was committed since the last
// successful Sync, and checkpoints only then or while a checkpoint is
// pending. A failed sync is returned by every later call, because the
// kernel may already have dropped the pages it could not write. A failed
// checkpoint is returned once, as a CheckpointError, and tried again by the
// next Sync: the log it could not copy is already durable.
func (s *Syncer) Sync(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failure != nil {
		return s.failure
	}
	version, err := s.dataVersion(ctx)
	if err != nil {
		return fmt.Errorf("read database version: %w", err)
	}
	if version == s.synced {
		if s.pending.Load() {
			return s.checkpoint(ctx)
		}
		return nil
	}
	started := time.Now()
	err = s.syncLog()
	took := time.Since(started)
	s.syncs.Add(1)
	s.syncNanos.Add(int64(took))
	s.durations.Observe(took)
	if err != nil {
		s.failure = fmt.Errorf("database sync failed: %w", err)
		return s.failure
	}
	s.synced = version
	return s.checkpoint(ctx)
}

// CheckpointError is the error of a Sync that made every commit durable, but
// could not copy the log into the database. The next Sync tries that again.
type CheckpointError struct{ Err error }

func (e *CheckpointError) Error() string { return "checkpoint database: " + e.Err.Error() }
func (e *CheckpointError) Unwrap() error { return e.Err }

// checkpoint copies the log into the database as far as no reader's
// snapshot holds it back. PASSIVE waits for no lock, so commits go on
// meanwhile. The checkpoint syncs the log before it copies, so it never
// writes a commit to the database that the log does not hold durably.
func (s *Syncer) checkpoint(ctx context.Context) error {
	var busy, log, copied int64
	if err := s.conn.QueryRowContext(ctx, "PRAGMA wal_checkpoint(PASSIVE)").Scan(&busy, &log, &copied); err != nil {
		s.pending.Store(true)
		return &CheckpointError{Err: err}
	}
	s.pending.Store(busy != 0 || copied < log)
	return nil
}

// syncLog flushes the "-wal" file. It holds every commit not yet copied into
// the database, and a checkpoint syncs the database before the log is
// reused, so the log is the only file a commit leaves unsynced.
func (s *Syncer) syncLog() error {
	log, err := os.Open(s.wal)
	if errors.Is(err, fs.ErrNotExist) {
		// SQLite deletes the log only when its last connection closes,
		// after copying it into the database and syncing that. The
		// Syncer's own connection normally prevents this.
		return nil
	}
	if err != nil {
		return err
	}
	defer log.Close()
	info, err := log.Stat()
	if err != nil {
		return err
	}
	if err := s.fileSync(log); err != nil {
		return err
	}
	if s.log != nil && os.SameFile(s.log, info) {
		return nil
	}
	// SQLite syncs the directory of a new log at the log's first sync,
	// which with synchronous=NORMAL is the first checkpoint.
	dir, err := os.Open(s.dir)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := s.dirSync(dir); err != nil {
		return err
	}
	s.log = info
	return nil
}

// Stats reports the syncs that flushed a file since Open, the time they
// took, and the time of each, and whether the database's connections sync
// with F_FULLFSYNC (fullfsync) and checkpoint with it (checkpoint_fullfsync).
type Stats struct {
	Syncs     int64
	Time      time.Duration
	Durations latency.Snapshot

	FullFsync, CheckpointFullFsync bool
}

func (s *Syncer) Stats() Stats {
	return Stats{
		Syncs: s.syncs.Load(), Time: time.Duration(s.syncNanos.Load()), Durations: s.durations.Snapshot(),
		FullFsync: s.fullFsync, CheckpointFullFsync: s.checkpointFullFsync,
	}
}

// Close releases the Syncer's connection. It does not sync.
func (s *Syncer) Close() error {
	return s.conn.Close()
}
