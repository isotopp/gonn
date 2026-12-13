// Package walsync makes the commits of a SQLite database durable on demand.
//
// The databases run in WAL mode with synchronous=NORMAL, so a commit is a
// write to the "-wal" file that does not wait for the disk. A Syncer flushes
// that file with the same system call as the cycbuffs use, which makes every
// commit before the call durable. It does not checkpoint: a checkpoint syncs
// the log only when it can copy frames into the database, and a reader that
// holds an old snapshot can stop it from copying any.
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

	"gonn/internal/latency"
)

// AddPragmas adds the platform's sync settings to the _pragma parameters of a
// database URI. On macOS SQLite's own syncs then use F_FULLFSYNC, as the
// cycbuffs and a Syncer do. Elsewhere it adds nothing.
func AddPragmas(params url.Values) {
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

	fullFsync, checkpointFullFsync bool

	syncs, syncNanos atomic.Int64
	durations        latency.Histogram
}

// Open starts watching the database at path through a connection of its own
// from db, which it holds until Close. Commits made after Open count as
// changes, so call it before the schema is created or migrated. fileSync, if
// not nil, replaces the system call that flushes a file, so tests can count
// and fail syncs.
func Open(ctx context.Context, db *sql.DB, path string, fileSync func(*os.File) error) (*Syncer, error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	s := &Syncer{
		conn: conn, wal: path + "-wal", dir: filepath.Dir(path),
		fileSync: datasync, dirSync: (*os.File).Sync,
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

// Sync makes every transaction committed before the call durable. It syncs
// no file if nothing was committed since the last successful Sync. A failed
// sync is returned by every later call, because the kernel may already have
// dropped the pages it could not write.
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
