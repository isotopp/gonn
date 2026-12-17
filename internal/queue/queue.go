// Package queue persists pending delivery references independently for each peer.
package queue

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite"

	"gonn/internal/disksync"
	"gonn/internal/sqlbatch"
	"gonn/internal/walsync"
)

const (
	schemaVersion = 2
	mutationBatch = 128
)

const initialSchema = `
CREATE TABLE entries (
	sequence    INTEGER PRIMARY KEY AUTOINCREMENT,
	message_id  TEXT NOT NULL UNIQUE COLLATE BINARY,
	queued_at   INTEGER NOT NULL,
	retry_at    INTEGER
);
CREATE INDEX entries_by_age ON entries (queued_at, sequence);
`

// Entry names one pending delivery. Sequence identifies its original enqueued
// instance even after removal and a later append of the same Message-ID.
type Entry struct {
	Sequence  int64
	MessageID string
	QueuedAt  time.Time
}

// Store owns one peer's queue. A single connection for reads and writes
// permits frequent WAL checkpoints without long-running read transactions
// retaining the old WAL. A second connection, which holds no transaction
// between calls, watches for commits to sync.
type Store struct {
	db      *sql.DB
	appends *sqlbatch.Batcher[appendRequest]
	syncer  *walsync.Syncer

	mu    sync.Mutex
	taken map[string]struct{} // Message-IDs, see Take.
}

// Options size the append batches and replace the file sync for tests.
type Options struct {
	// BatchSize limits how many concurrent appends share one transaction.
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

// DefaultCheckpointPages is Options.CheckpointPages when zero: 16 times the
// 64 pages a queue used to checkpoint at, about 4 MiB. A downstream fed at
// full load takes about 85 pages a second, so only a sync round that stalls
// for many seconds lets an append checkpoint. journal_size_limit still
// trims the log after each checkpoint.
const DefaultCheckpointPages = 1024

// Open creates or recovers one queue. SQLite applies only committed WAL frames
// and leaves the indexed backlog in the database rather than scanning it.
func Open(ctx context.Context, path string) (*Store, error) {
	return OpenWithOptions(ctx, path, Options{})
}

// OpenWithOptions creates or recovers one queue with the given Options.
func OpenWithOptions(ctx context.Context, path string, options Options) (*Store, error) {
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
	params.Add("_pragma", "busy_timeout(1000)")
	params.Add("_pragma", disksync.Synchronous)
	// Savepoint and statement journals stay in memory instead of a temporary
	// file, which otherwise costs a write system call for every page changed.
	params.Add("_pragma", "temp_store(MEMORY)")
	params.Add("_pragma", "journal_size_limit(524288)")
	if options.CheckpointPages <= 0 {
		options.CheckpointPages = DefaultCheckpointPages
	}
	walsync.AddPragmas(params, options.CheckpointPages)
	uri.RawQuery = params.Encode()
	db, err := openDB(uri.String(), options.Connector)
	if err != nil {
		return nil, err
	}
	// The Syncer takes one connection for good, the store uses the other.
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(2)
	// Watch before the schema is written, so the first Sync covers it.
	syncer, err := walsync.Open(ctx, db, path, options.FileSync)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open outbound queue %q: %w", path, err)
	}
	if err := openSchema(ctx, db); err != nil {
		_ = syncer.Close()
		_ = db.Close()
		return nil, fmt.Errorf("open outbound queue %q: %w", path, err)
	}
	store := &Store{db: db, syncer: syncer, taken: make(map[string]struct{})}
	store.appends = sqlbatch.New(options.BatchSize, store.appendBatch)
	return store, nil
}

func openSchema(ctx context.Context, db *sql.DB) error {
	var mode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode = WAL").Scan(&mode); err != nil {
		return err
	}
	if mode != "wal" {
		return fmt.Errorf("expected WAL journal mode, got %q", mode)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err = tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case 0:
		if _, err = tx.ExecContext(ctx, initialSchema); err != nil {
			return err
		}
	case 1:
		if _, err := tx.ExecContext(ctx, "ALTER TABLE entries ADD COLUMN retry_at INTEGER"); err != nil {
			return err
		}
	case schemaVersion:
	default:
		return fmt.Errorf("unsupported queue schema version %d", version)
	}
	if version != schemaVersion {
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
			return err
		}
	}
	return tx.Commit()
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

// Close finishes the append batch in progress and closes the database. It
// does not sync.
func (s *Store) Close() error {
	s.appends.Close()
	_ = s.syncer.Close()
	return s.db.Close()
}

const insertEntry = `
	INSERT INTO entries (message_id, queued_at) VALUES (?, ?)
	ON CONFLICT (message_id) DO NOTHING`

const deleteExpired = `
	DELETE FROM entries WHERE sequence IN (
	    SELECT sequence FROM entries WHERE queued_at <= ?
	    ORDER BY queued_at, sequence LIMIT ?
	)`

// Enqueue adds an ID at most once while it remains pending. A nonzero cutoff
// also removes one bounded batch of older work. An expired instance of the
// offered ID does not prevent a fresh entry from being accepted.
func (s *Store) Enqueue(ctx context.Context, messageID string, at, cutoff time.Time) error {
	return s.EnqueueAsync(ctx, messageID, at, cutoff)()
}

// EnqueueAsync hands the append to the queue's writer and returns a function
// that waits for its result. Concurrent appends share one transaction.
func (s *Store) EnqueueAsync(ctx context.Context, messageID string, at, cutoff time.Time) func() error {
	return s.appends.Submit(ctx, appendRequest{ctx: ctx, messageID: messageID, at: at, cutoff: cutoff})
}

type appendRequest struct {
	ctx       context.Context
	messageID string
	at        time.Time
	cutoff    time.Time
}

func (s *Store) appendBatch(requests []appendRequest) []error {
	// One bounded expiry per batch, at the oldest cutoff, removes only work
	// that every request in the batch considers expired.
	var oldest time.Time
	for _, request := range requests {
		if !request.cutoff.IsZero() && (oldest.IsZero() || request.cutoff.Before(oldest)) {
			oldest = request.cutoff
		}
	}
	return sqlbatch.InTransaction(s.db, len(requests), func(ctx context.Context, tx *sql.Tx, i int) error {
		request := requests[i]
		if err := request.ctx.Err(); err != nil {
			return err
		}
		if i == 0 && !oldest.IsZero() {
			if _, err := tx.ExecContext(ctx, deleteExpired, oldest.UnixNano(), mutationBatch); err != nil {
				return err
			}
		}
		if !request.cutoff.IsZero() {
			if _, err := tx.ExecContext(ctx, "DELETE FROM entries WHERE message_id = ? AND queued_at <= ?",
				request.messageID, request.cutoff.UnixNano()); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, insertEntry, request.messageID, request.at.UnixNano())
		return err
	})
}

// Newest returns up to limit undelivered entries strictly newer than cutoff.
// A zero cutoff includes every entry.
func (s *Store) Newest(ctx context.Context, cutoff time.Time, limit int) ([]Entry, error) {
	return s.newest(ctx, cutoff, nil, limit)
}

// NewestEligible selects pending entries whose retry times have arrived,
// ordered by original acceptance time. A deferred head cannot hide older work.
func (s *Store) NewestEligible(ctx context.Context, cutoff, now time.Time, limit int) ([]Entry, error) {
	return s.newest(ctx, cutoff, &now, limit)
}

func (s *Store) newest(ctx context.Context, cutoff time.Time, now *time.Time, limit int) ([]Entry, error) {
	if limit <= 0 {
		return nil, nil
	}
	minimum := int64(math.MinInt64)
	if !cutoff.IsZero() {
		minimum = cutoff.UnixNano()
	}
	query := "SELECT sequence, message_id, queued_at FROM entries WHERE queued_at > ?"
	args := []any{minimum}
	if now != nil {
		query += " AND (retry_at IS NULL OR retry_at <= ?)"
		args = append(args, now.UnixNano())
	}
	query += " ORDER BY queued_at DESC, sequence DESC LIMIT ?"
	rows, err := s.db.QueryContext(ctx, query, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []Entry
	for rows.Next() {
		var entry Entry
		var nanoseconds int64
		if err := rows.Scan(&entry.Sequence, &entry.MessageID, &nanoseconds); err != nil {
			return nil, err
		}
		entry.QueuedAt = time.Unix(0, nanoseconds).UTC()
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

// Ack removes exactly the returned delivery entry and reports whether it was
// still pending. A stale acknowledgement cannot remove another instance.
func (s *Store) Ack(ctx context.Context, entry Entry) (bool, error) {
	result, err := s.db.ExecContext(ctx, "DELETE FROM entries WHERE sequence = ? AND message_id = ?", entry.Sequence, entry.MessageID)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count != 0, err
}

// Defer gives entries back, to be offered again at retryAt. It updates only
// the original, still-pending sequence and cannot recreate removed work. After
// an error the entries stay taken.
func (s *Store) Defer(ctx context.Context, entries []Entry, retryAt time.Time) error {
	if len(entries) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, entry := range entries {
		if _, err := tx.ExecContext(ctx, `
			UPDATE entries SET retry_at = ? WHERE sequence = ? AND message_id = ?`,
			retryAt.UnixNano(), entry.Sequence, entry.MessageID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.Release(entries)
	return nil
}

// Expire removes the oldest entries at or before cutoff in a bounded write.
// The limit is capped at 128. A caller can repeat until no entries remain.
func (s *Store) Expire(ctx context.Context, cutoff time.Time, limit int) (int64, error) {
	if cutoff.IsZero() || limit <= 0 {
		return 0, nil
	}
	result, err := s.db.ExecContext(ctx, deleteExpired, cutoff.UnixNano(), min(limit, mutationBatch))
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

// CountWaiting counts pending deliveries, excluding the active sequences and
// arrivals at or before a nonzero retention cutoff. Retry time is immaterial.
func (s *Store) CountWaiting(ctx context.Context, cutoff time.Time, inFlight []int64) (int64, error) {
	filter, args := waitingFilter(cutoff, inFlight)
	var count int64
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM entries WHERE "+filter, args...).Scan(&count)
	return count, err
}

func waitingFilter(cutoff time.Time, inFlight []int64) (string, []any) {
	minimum := int64(math.MinInt64)
	if !cutoff.IsZero() {
		minimum = cutoff.UnixNano()
	}
	filter := "queued_at > ?"
	args := []any{minimum}
	if len(inFlight) != 0 {
		filter += " AND sequence NOT IN (" + strings.Repeat("?,", len(inFlight)-1) + "?)"
		for _, sequence := range inFlight {
			args = append(args, sequence)
		}
	}
	return filter, args
}

// Purge removes the entries present when it begins in bounded transactions.
// Entries enqueued concurrently receive higher sequence numbers and survive.
func (s *Store) Purge(ctx context.Context) (int64, error) {
	return s.PurgeWaiting(ctx, time.Time{}, nil)
}

// PurgeWaiting removes waiting entries up to the initial sequence high-water
// mark. The caller fences new transfers until the purge ends.
func (s *Store) PurgeWaiting(ctx context.Context, cutoff time.Time, inFlight []int64) (int64, error) {
	var last int64
	if err := s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(sequence), 0) FROM entries").Scan(&last); err != nil {
		return 0, err
	}
	filter, args := waitingFilter(cutoff, inFlight)
	query := "DELETE FROM entries WHERE sequence IN (SELECT sequence FROM entries WHERE " +
		filter + " AND sequence <= ? ORDER BY sequence LIMIT ?)"
	args = append(args, last, mutationBatch)
	var total int64
	for {
		result, err := s.db.ExecContext(ctx, query, args...)
		if err != nil {
			return total, err
		}
		count, err := result.RowsAffected()
		total += count
		if err != nil || count < mutationBatch {
			return total, err
		}
	}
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
