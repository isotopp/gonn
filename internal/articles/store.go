package articles

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/bloom"
	"github.com/cockroachdb/pebble/v2/vfs"

	"gonn/internal/latency"
	"gonn/internal/pebblefs"
	"gonn/internal/sqlbatch"
)

// Dirname is the name of a site's article store in its storage directory.
const Dirname = "articles.pebble"

// ErrClosed is returned by a Store after Close.
var ErrClosed = errors.New("article store is closed")

// State says whether the store takes new articles.
type State = pebblefs.State

const (
	Running = pebblefs.Running
	// Full means that the disk is full. Filing is refused, and what was
	// being filed may have to wait for space.
	Full = pebblefs.Full
	// Failed means that the disk failed or that the store is damaged. It
	// lasts until a restart.
	Failed = pebblefs.Failed
)

// Store keeps the metadata of a site's articles in a Pebble database: their
// history, body locators, group numbers and ownership. keys.go describes how.
//
// One goroutine, the writer, applies all changes, a batch at a time. It is
// the only lock: what it reads cannot change before it commits. Readers never
// wait for it, and read from one consistent view of the database.
type Store struct {
	base   vfs.FS // as Check reads it
	path   string
	disk   *pebblefs.Disk
	db     *pebble.DB
	writer *sqlbatch.Batcher[*change]

	// weeks are the weeks that have history, newest first. A slice is never
	// changed once it is here. A new week is added before its first entry
	// can be read, and a forgotten one is removed after its last entry could
	// be. See read.
	weeks  atomic.Pointer[[]week]
	recent recent

	// lowest helps readers past the oldest entries of a group or a buffer
	// when these are gone.
	lowest lowest

	// The writer's own: the last history ID, the high-water mark of every
	// group that has one, the spans of all weeks with history, and the newest
	// week that expiry has begun to forget.
	lastID    int64
	marks     map[string]*mark
	spans     map[week]span
	forgotten week

	// damage is set when Pebble has found a damaged block.
	damage atomic.Pointer[error]

	closeOnce sync.Once
	closeErr  error
	// abandoned is closed when Close gives up on a commit that waits.
	abandoned chan struct{}
	// stopping is closed by StopWaiting. gaveUp is set once the writer has
	// then left a commit behind.
	stopping chan struct{}
	stopOnce sync.Once
	gaveUp   atomic.Pointer[error]
	// reading is held by readers while they use the database, so that Close
	// does not take it away. Its writer is Close alone.
	reading sync.RWMutex
	closed  atomic.Bool

	syncMu sync.Mutex
	synced atomic.Uint64 // the commits that the last good sync covered
	syncs  durations

	batches durations
	filings atomic.Int64
}

// Options size the store. Zero values select the defaults.
type Options struct {
	// CacheSize is how many bytes of the tables are kept in memory. Zero
	// selects 16 MiB for each processor, but between 256 MiB and 1 GiB.
	CacheSize int64
	// MemTableSize is how many bytes of changes are collected before they
	// are written to a table, DefaultMemTableSize if zero. Up to two such
	// collections are in memory.
	MemTableSize uint64
	// BatchSize limits how many concurrent filings share one commit. Zero
	// selects sqlbatch.DefaultSize.
	BatchSize int
	// Waiting, if set, is called when Open begins to wait, with what it waits
	// for: the error wraps ENOSPC on a full disk, and EMFILE or ENFILE if too
	// many files are open. It is called with nil when Open goes on.
	Waiting func(why error)
	// Faults let tests see and disturb what the store does to the disk.
	Faults Faults
}

// DefaultMemTableSize is Options.MemTableSize when zero.
const DefaultMemTableSize = 64 << 20

// DefaultCacheSize is Options.CacheSize when zero. It depends on the number of
// processors because Pebble divides the cache among them, four parts for each.
// If a part would be smaller than 4 MiB, it makes only four parts in all, and
// the searches of all connections then queue for their locks: on 18 processors
// that cost a tenth of the speed.
func DefaultCacheSize() int64 {
	return int64(min(max(16*runtime.GOMAXPROCS(0), 256), 1024)) << 20
}

// durations counts an operation and times it.
type durations struct {
	count, nanos atomic.Int64
	histogram    latency.Histogram
}

func (d *durations) observe(took time.Duration) {
	d.count.Add(1)
	d.nanos.Add(int64(took))
	d.histogram.Observe(took)
}

// Open opens the article store in the directory path, and creates an empty
// one if there is none. On a full disk, or without a file descriptor to create
// a file, it waits until ctx ends. It
// refuses a store that is in use (ErrInUse), and one with a damaged log or
// manifest (ErrDamaged), whose files it leaves as they are.
func Open(ctx context.Context, path string, options Options) (*Store, error) {
	return open(ctx, vfs.Default, path, options)
}

func open(ctx context.Context, base vfs.FS, path string, options Options) (*Store, error) {
	base = options.Faults.wrap(privateFS{base})
	s := &Store{base: base, path: path, disk: pebblefs.New(base), abandoned: make(chan struct{}), stopping: make(chan struct{})}
	opened := s.tellWaiting(options.Waiting)
	db, err := s.disk.Open(ctx, path, s.pebbleOptions(options))
	opened(err == nil)
	if err != nil {
		return nil, fmt.Errorf("open article store %q: %w", path, err)
	}
	s.db = db
	if err := s.load(ctx); err != nil {
		_ = s.disk.Close(ctx, db)
		return nil, fmt.Errorf("open article store %q: %w", path, err)
	}
	s.writer = sqlbatch.New(options.BatchSize, s.apply)
	return s, nil
}

// tellWaiting calls tell when opening begins to wait. The function it
// returns must be called after that. It tells the end of the waiting if the
// store was opened.
func (s *Store) tellWaiting(tell func(why error)) (opened func(ok bool)) {
	if tell == nil {
		return func(bool) {}
	}
	stop, waited := make(chan struct{}), make(chan bool, 1)
	go func() {
		tick := time.NewTicker(giveUpEvery)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				waited <- false
				return
			case <-tick.C:
				if state, err := s.disk.State(); state == Full && s.disk.Held() > 0 {
					tell(err)
					waited <- true
					return
				}
			}
		}
	}()
	return func(ok bool) {
		close(stop)
		if <-waited && ok {
			tell(nil)
		}
	}
}

func (s *Store) pebbleOptions(options Options) *pebble.Options {
	o := &pebble.Options{
		CacheSize: options.CacheSize, MemTableSize: options.MemTableSize, Logger: logger{},
		// Two compactions when one cannot keep up.
		CompactionConcurrencyRange: func() (lower, upper int) { return 1, 2 },
		EventListener: &pebble.EventListener{
			// Without this function Pebble ends the process. With it, whoever
			// reads the block gets an error. Pebble may hold locks here.
			DataCorruption: func(info pebble.DataCorruptionInfo) {
				s.markDamaged(fmt.Errorf("article store is damaged: %s: %w", info.Path, info.Details))
			},
		},
	}
	if o.CacheSize == 0 {
		o.CacheSize = DefaultCacheSize()
	}
	if o.MemTableSize == 0 {
		o.MemTableSize = DefaultMemTableSize
	}
	// Most searches of history are for IDs that are not there. The filters
	// answer those without reading the tables. See also Store.read. With 10
	// bits for each key instead of 16, one search in eight reads a table in
	// vain when there are 13 weeks of history, and one in two with 52 weeks.
	for i := range o.Levels {
		o.Levels[i].FilterPolicy = bloom.FilterPolicy(16)
	}
	return o
}

// load reads what the writer keeps in memory.
func (s *Store) load(ctx context.Context) error {
	s.recent.added = map[hash]addition{}
	s.marks = map[string]*mark{}
	s.spans = map[week]span{}
	s.weeks.Store(&[]week{})
	var weeks []week
	err := s.read(ctx, func(v view) error {
		value, found, err := v.get([]byte(lastIDKey))
		if err != nil {
			return err
		}
		if found {
			if s.lastID, err = decodeNumber(value); err != nil {
				return err
			}
		}
		if value, found, err = v.get([]byte(forgottenKey)); err != nil {
			return err
		}
		if found {
			w, err := decodeNumber(value)
			if err != nil {
				return err
			}
			s.forgotten = week(w)
		}
		err = v.walk(prefixRange([]byte{markPrefix}), false, func(key, value []byte) (bool, error) {
			last, err := decodeNumber(value)
			s.marks[string(key[1:])] = &mark{group: string(key[1:]), last: last, stored: last}
			return true, err
		})
		if err != nil {
			return err
		}
		return v.walk(prefixRange([]byte{weekPrefix}), true, func(key, value []byte) (bool, error) {
			if len(key) != 3 {
				return false, errCorrupt
			}
			w := week(binary.BigEndian.Uint16(key[1:]))
			weeks = append(weeks, w)
			s.spans[w], err = decodeSpan(value)
			return true, err
		})
	})
	s.weeks.Store(&weeks)
	return err
}

// logger passes on what Pebble reports as an error. Its other messages are
// about the normal course of flushes and compactions.
type logger struct{}

func (logger) Infof(string, ...any) {}
func (logger) Errorf(format string, args ...any) {
	slog.Error("article store: " + fmt.Sprintf(format, args...))
}

// Fatalf must not return: Pebble calls it where it cannot go on.
func (logger) Fatalf(format string, args ...any) {
	panic("article store: " + fmt.Sprintf(format, args...))
}

// privateFS makes the directory of the store and each file that is created or
// used again accessible to the owner only, because the store holds the keys that
// withdraw readers' posts.
type privateFS struct{ vfs.FS }

func (f privateFS) Create(name string, category vfs.DiskWriteCategory) (vfs.File, error) {
	file, err := f.FS.Create(name, category)
	return f.file(name, file, err)
}

func (f privateFS) OpenReadWrite(name string, category vfs.DiskWriteCategory, opts ...vfs.OpenOption) (vfs.File, error) {
	file, err := f.FS.OpenReadWrite(name, category, opts...)
	return f.file(name, file, err)
}

func (f privateFS) Lock(name string) (io.Closer, error) {
	lock, err := f.FS.Lock(name)
	if err == nil {
		if err = f.hide(name); err != nil {
			return nil, errors.Join(err, lock.Close())
		}
	}
	return lock, err
}

func (f privateFS) file(name string, file vfs.File, err error) (vfs.File, error) {
	if err == nil {
		if err = f.hide(name); err != nil {
			return nil, errors.Join(err, file.Close())
		}
	}
	return file, err
}

// hide changes the mode by name, because opening a lock file again and closing
// it would give up the lock. Only files on a real disk have a mode.
func (f privateFS) hide(name string) error {
	if f.FS != vfs.Default {
		return nil
	}
	return os.Chmod(name, 0o600)
}

func (f privateFS) MkdirAll(dir string, _ fs.FileMode) error { return f.FS.MkdirAll(dir, 0o700) }
func (f privateFS) Unwrap() vfs.FS                           { return f.FS }

// State returns the state, with the reason if it is not Running. It never
// blocks, and is cheap enough for every article.
func (s *Store) State() (State, error) {
	state, err := s.disk.State()
	if damage := s.damage.Load(); damage != nil && state != Failed {
		return Failed, *damage
	}
	return state, err
}

// Changed reports whether anything was committed since the last successful
// Sync. After a failure of the disk it reports true, because a sync has to
// report that.
func (s *Store) Changed() bool {
	state, _ := s.disk.State()
	return state == Failed || s.recent.commits.Load() != s.synced.Load()
}

// Sync makes every change durable that was acknowledged before the call.
// Filing does not wait for it. It writes nothing if nothing was committed
// since the last successful Sync. Once the disk has failed it returns the
// failure, and if writes wait an error that wraps ENOSPC, or EMFILE or ENFILE. It says nothing of damage, which State does.
func (s *Store) Sync(ctx context.Context) error {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	if s.closed.Load() {
		return ErrClosed
	}
	if state, err := s.disk.State(); state == Failed {
		return err
	}
	// A commit is counted before it is acknowledged, so the count covers
	// every change that the caller can mean.
	commits := s.recent.commits.Load()
	if commits == s.synced.Load() {
		return nil
	}
	started := time.Now()
	err := s.disk.Sync(ctx, s.db)
	s.syncs.observe(time.Since(started))
	if errors.Is(err, pebble.ErrClosed) {
		return ErrClosed
	}
	if err == nil {
		s.synced.Store(commits)
	}
	return err
}

// SyncStats reports the syncs since the store was opened that wrote to the
// disk.
type SyncStats struct {
	Syncs     int64
	Time      time.Duration
	Durations latency.Snapshot
}

// SyncStats reports the syncs since Open.
func (s *Store) SyncStats() SyncStats {
	return SyncStats{
		Syncs: s.syncs.count.Load(), Time: time.Duration(s.syncs.nanos.Load()),
		Durations: s.syncs.histogram.Snapshot(),
	}
}

// FilingStats reports the writer's work on filings since Open.
func (s *Store) FilingStats() FilingStats {
	return FilingStats{
		Batches: s.batches.count.Load(), Items: s.filings.Load(), Busy: time.Duration(s.batches.nanos.Load()),
		Durations: s.batches.histogram.Snapshot(),
	}
}

// giveUpEvery is how often Close looks whether the writes it waits for are
// being held.
const giveUpEvery = 50 * time.Millisecond

// StopWaiting is called when gonn begins to stop, before Close. From then on, a
// change that finds no space does not wait for it: it returns an error that
// wraps ENOSPC, or EMFILE or ENFILE, as those that wait now do. Whether such a change is stored
// shows only when the store is opened again, as after a kill. So after the
// first of them the store takes no more changes. With enough space nothing is
// different.
func (s *Store) StopWaiting() { s.stopOnce.Do(func() { close(s.stopping) }) }

// Close finishes the filings that are queued and closes the store. If it
// cannot, because the disk has failed or is so full that writes wait, it
// leaves the files as if the process had been killed and returns the reason.
// The filings that still wait get it too: whether they are stored shows only
// when the store is opened again. Calls that come later return ErrClosed.
//
// It does the same when ctx ends, and returns its error. ctx is for what the
// store does not notice: a disk that neither finishes an operation nor fails
// it.
func (s *Store) Close(ctx context.Context) error {
	s.closeOnce.Do(func() { s.closeErr = s.close(ctx) })
	return s.closeErr
}

func (s *Store) close(ctx context.Context) error {
	finished := make(chan struct{})
	go func() {
		s.writer.Close()
		s.reading.Lock()
		s.closed.Store(true)
		s.reading.Unlock()
		close(finished)
	}()
	tick := time.NewTicker(giveUpEvery)
	defer tick.Stop()
	for {
		select {
		case <-finished:
			if why := s.gaveUp.Load(); why != nil {
				return s.abandon(*why)
			}
			return s.disk.Close(ctx, s.db)
		case <-s.disk.Failed():
			_, err := s.disk.State()
			return s.abandon(err)
		case <-ctx.Done():
			return s.abandon(ctx.Err())
		case <-tick.C:
			if err := s.disk.Stuck(); err != nil {
				return s.abandon(err)
			}
		}
	}
}

// abandon closes the store without waiting for the commit in progress, which
// may never return. The database stays open, so readers may go on.
func (s *Store) abandon(reason error) error {
	s.closed.Store(true)
	close(s.abandoned)
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	_ = s.disk.Close(ended, s.db)
	return reason
}
