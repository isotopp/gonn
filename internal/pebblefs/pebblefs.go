// Package pebblefs stands between Pebble and the filesystem, and keeps the
// promises that gonn makes about its article store and Pebble does not.
//
// # Errors
//
// Pebble ends the process when it cannot write its log or its manifest. So
// no write error reaches it. A write that finds the disk full is held and
// tried again until there is space. Only a compaction gives up instead, so that
// Pebble deletes what it has written, and starts again later. A file that
// cannot be opened or created because too many are open is treated in the same
// way, and the error then says so. After any other error the Disk has failed:
// that write and every later one is held for good, until gonn restarts.
//
// A failed sync is never just repeated, because the kernel may have dropped the
// data it could not write, and a second sync would then succeed without it. If
// it failed for lack of space, which some filesystems say only then, the data is
// written again first. If it is a new table, Pebble deletes it and writes another
// one; for all other files the Disk keeps what was written since the last sync.
// Only the entries of a directory cannot be written again. Without space to sync
// one, and after any other failed sync, the Disk has failed.
//
// Reading goes on in both cases: DB.Get, iterators and their clones never
// wait for a write. Two other calls do wait while a write of the manifest is
// held, and after a failure for good. They are DB.Metrics and Snapshot.Close,
// so readers should use an iterator for a consistent view, not a snapshot. For
// the statistics there are Written and Size, which do not wait for writes, and
// CompactionDebt, which gives up after half a second.
//
// After a failure, a Pebble call that writes never returns. So a caller that
// commits must also wait for Failed. Open, Sync and Close do so themselves.
//
// # Reading
//
// A flush or a compaction that cannot read a table, or finds it damaged, is a
// failure too. Pebble would try again for ever, and once enough tables wait
// on level 0 it lets no commit through, without an error. Pebble tells only
// its EventListener, so the Disk listens there, and passes everything on to
// the listener in the options.
//
// An error that a reader meets is not a failure of the Disk. The reader gets
// it. But if the data is damaged, Pebble calls EventListener.DataCorruption
// first, for readers and compactions alike, and without such a function it
// ends the process. So whoever opens the store must set one. It may be called
// with locks of Pebble held, and must not call the database.
//
// # Syncs
//
// Pebble can acknowledge a commit before its log is written, which loses
// commits when the process is killed, or after the log is synced, which is
// slow. gonn wants the middle: a commit that survives the process, and a
// sync once in each sync round. So the store commits with pebble.Sync, and
// the Disk leaves out the sync of the log unless Sync has asked for one. By
// then Pebble has written the log, so the commit survives the process.
//
// Only the log is treated this way. Pebble deletes a log once its content is
// in synced tables and in a synced manifest, so the syncs of all other files
// and of the directory are always made. A log is also synced when Pebble
// closes it, before the next log is created: a later Sync reaches only the
// log in use, and after a power loss Pebble refuses a log that ends in the
// middle unless it is the last one.
//
// The Disk also adds syncs, around the change to a new manifest. See
// settleMarker.
//
// # Damage
//
// Pebble takes a damaged record of the log for its end, and loses all records
// after it without an error. So the Disk notes in the log how far it is
// synced, and Open refuses a log that is not valid up to there. See damage.go.
//
// All this depends on how Pebble uses its files. Run this package's tests
// again, with GONN_POWER_LOSSES=50000 and GONN_KILLS=12, whenever Pebble is
// updated.
package pebblefs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/vfs"
)

const (
	// reserve is the free space below which the disk counts as full. The
	// store's owner stops filing then and leaves the rest to expiry and to
	// Pebble's flushes and compactions. These free space only at their end,
	// when Pebble deletes the files that they replace, and need some until
	// then.
	reserve = 10 << 20
	// enough is the free space at which a disk stops being full. It is more
	// than the reserve, so that the state does not change with every megabyte
	// that comes and goes.
	enough = 2 * reserve
	// retryEvery is the pause before a held write is tried again.
	retryEvery = 50 * time.Millisecond
	// The free space is read every spaceEvery, also when nothing is written:
	// another program may fill the disk or make room. It is read early when
	// Pebble has written spaceAfter bytes, because at full speed it can use
	// up the reserve between two readings.
	spaceEvery = 500 * time.Millisecond
	spaceAfter = 1 << 20
)

// ErrFull says that the disk is full. It wraps ENOSPC, so it counts as a
// temporary failure wherever gonn sorts its storage errors.
var ErrFull = fmt.Errorf("article store: %w", syscall.ENOSPC)

// These say that a file could not be opened, because gonn or the whole system
// has too many open. They are temporary too.
var (
	errTooManyFiles         = fmt.Errorf("article store: %w", syscall.EMFILE)
	errTooManyFilesInSystem = fmt.Errorf("article store: %w", syscall.ENFILE)
)

// lack returns what an operation that failed with err can wait for: ErrFull or
// one of the errors above. It returns nil if err is a failure. Only an operation
// that opens a file can lack a descriptor.
func lack(op string, err error) error {
	switch {
	case vfs.IsNoSpaceError(err):
		return ErrFull
	case op != "create" && op != "open" && op != "opendir":
		return nil
	case errors.Is(err, syscall.EMFILE):
		return errTooManyFiles
	case errors.Is(err, syscall.ENFILE):
		return errTooManyFilesInSystem
	default:
		return nil
	}
}

// Failure is an error after which the store takes no more writes until gonn
// restarts. Its text is that of Err. Package admissionstate recognizes it by
// the method Permanent, whatever Err is: a sync can fail with ENOSPC, which
// is temporary only for a write.
type Failure struct{ Err error }

func (f *Failure) Error() string { return f.Err.Error() }
func (f *Failure) Unwrap() error { return f.Err }

// Permanent is always true.
func (f *Failure) Permanent() bool { return true }

// State says whether the store can take new articles.
type State int

const (
	// Running is the normal state.
	Running State = iota
	// Full means that a write is held for lack of space or of a file
	// descriptor, or that less than 10 MB were free and 20 MB are not yet. New filings should be refused. In
	// the last case, writes that free space, such as those of expiry, still
	// get through.
	Full
	// Failed means that a write or a sync failed, or that a flush or a
	// compaction could not read. It lasts until a restart.
	Failed
)

func (s State) String() string {
	switch s {
	case Running:
		return "running"
	case Full:
		return "full"
	default:
		return "failed"
	}
}

// Disk carries one Pebble database. Create it with New, open the database
// with Open, and close both with Close.
type Disk struct {
	base vfs.FS
	path string // of the database, set by Open

	failOnce sync.Once
	failed   chan struct{} // closed by the first failure
	err      error         // the first failure, a *Failure, set before failed is closed

	stopOnce sync.Once
	stopped  chan struct{} // closed when nothing more may be written

	closeOnce sync.Once
	closeErr  error

	closeMu sync.Mutex     // guards closing, and running against a late Add
	closing bool           // no new rounds
	running sync.WaitGroup // rounds and questions that may still reach the database

	compactions compactions

	// flushStarved is set from a flush that could not sync its table for lack of
	// space until a flush succeeds.
	flushStarved atomic.Bool

	held     atomic.Int64          // operations being held
	heldFor  atomic.Pointer[error] // what the last of them lacked
	rounds   atomic.Int64          // calls of Sync so far
	syncing  atomic.Int64          // the number of rounds in running
	space    atomic.Pointer[space] // the last reading, never nil
	spaceMu  sync.Mutex            // held while space is read and replaced
	written  atomic.Int64          // bytes since the last early reading
	readSoon chan struct{}         // asks for an early reading
	synced   atomic.Pointer[claim] // what the last sync of a log covered, or nil

	counts writeCounts   // see Written
	debt   debtQuestions // see CompactionDebt
}

// space is a reading of the free space. err is set if it could not be read.
type space struct {
	free uint64
	err  error
	full bool // too little is free
}

// New returns a Disk on base, which is vfs.Default outside tests.
func New(base vfs.FS) *Disk {
	d := &Disk{
		base:     base,
		failed:   make(chan struct{}),
		stopped:  make(chan struct{}),
		readSoon: make(chan struct{}, 1),
	}
	d.space.Store(&space{err: errors.New("free space not read yet")})
	return d
}

// Open opens the database in the directory path, and creates it if there is
// none. It takes opts and changes what the Disk needs otherwise. A Disk opens
// one database, once.
//
// It refuses three databases before it changes anything: one in a format that
// is too new, one that another process uses (ErrInUse), and one whose log or
// manifest is damaged (ErrDamaged). It does not look for damage in the tables.
// Verify does.
//
// Opening a database writes, so on a full disk Open waits for space, and
// State says so meanwhile. It returns an error when the disk fails or ctx
// ends. After an error nothing more is written. Pebble may have opened the
// database all the same, at the moment when ctx ended or behind a held
// write. The directory then stays locked until the process ends, so a second
// Open in this process can fail because the database is in use.
func (d *Disk) Open(ctx context.Context, path string, opts *pebble.Options) (*pebble.DB, error) {
	if err := checkFormat(d.base, path); err != nil {
		return nil, err
	}
	d.path = path
	go d.watchSpace()
	opts = d.configure(opts)
	var db *pebble.DB
	err := d.run(ctx, false, func() (err error) {
		db, err = openChecked(d.base, path, opts)
		return err
	})
	if err != nil {
		d.stop()
		return nil, err
	}
	// The directory may not have existed for the first reading.
	d.readSpace()
	return db, nil
}

// openChecked opens the database unless a log or the manifest is damaged.
// See checkFiles. It holds the lock of the database from before the check.
func openChecked(base vfs.FS, path string, opts *pebble.Options) (*pebble.DB, error) {
	if _, err := base.Stat(path); err == nil {
		lock, err := pebble.LockDirectory(path, opts.FS)
		if err != nil {
			return nil, err
		}
		defer lock.Close() // The database keeps its own hold on it.
		if err := checkFiles(base, path); err != nil {
			return nil, err
		}
		opts.Lock = lock
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	db, err := pebble.Open(path, opts)
	if pebble.IsCorruptionError(err) {
		err = fmt.Errorf("%w: %w", ErrDamaged, err)
	}
	return db, err
}

// Sync makes every commit durable that was acknowledged before the call. The
// commits must have been made with pebble.Sync.
//
// It returns the error of Stuck, and has then made nothing durable, if the
// round cannot finish because writes are held. Once the disk has failed it returns the
// failure, and after Close pebble.ErrClosed. If ctx ends first, the round may
// still finish later.
func (d *Disk) Sync(ctx context.Context, db *pebble.DB) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// A round that gave up is still waiting in Pebble. Without this check a
	// disk that stays full would collect one more with every round.
	if d.syncing.Load() > 0 {
		if err := d.Stuck(); err != nil {
			return err
		}
	}
	if err := d.beginRound(); err != nil {
		return err
	}
	d.rounds.Add(1)
	return d.run(ctx, true, func() error {
		defer d.endRound()
		// An empty record makes Pebble sync the log it is writing. If Pebble
		// has changed to a new log since, it has synced the old one.
		if err := db.LogData(nil, pebble.Sync); err != nil {
			return err
		}
		// The claim needs no sync. If it is lost, less is claimed.
		if synced := d.synced.Load(); synced != nil {
			return db.LogData(synced.record(), pebble.NoSync)
		}
		return nil
	})
}

// beginRound registers a round before it starts, so that Close waits for it
// also when Sync has given it up. A round that reached the database after
// Close would make Pebble panic.
func (d *Disk) beginRound() error {
	d.closeMu.Lock()
	defer d.closeMu.Unlock()
	if state, err := d.State(); state == Failed {
		return err
	}
	if d.closing {
		return pebble.ErrClosed
	}
	d.syncing.Add(1)
	d.running.Add(1)
	return nil
}

func (d *Disk) isClosing() bool {
	d.closeMu.Lock()
	defer d.closeMu.Unlock()
	return d.closing
}

func (d *Disk) endRound() {
	d.syncing.Add(-1)
	d.running.Done()
}

// Close closes the database, after the rounds that are still running. If it
// cannot finish, it leaves the files as if the process had been killed: the
// next Open recovers every acknowledged commit, but not in this process,
// because the database stays locked. It then returns the error of Stuck if
// writes are held, the failure if the disk has failed, or the error of ctx. ctx is for
// what neither of these shows: a sync that never ends, or a database that
// has stalled. If it has ended before the call, Close only stops the writing.
//
// No other call may use the database any more, reads included. Commits must
// have returned; a caller that cannot wait for them passes a ctx that has
// ended. Nothing new is written after Close. Further calls return the result
// of the first.
func (d *Disk) Close(ctx context.Context, db *pebble.DB) error {
	d.closeOnce.Do(func() {
		d.closeErr = d.close(ctx, db)
		d.stop()
	})
	return d.closeErr
}

func (d *Disk) close(ctx context.Context, db *pebble.DB) error {
	d.closeMu.Lock()
	d.closing = true
	d.closeMu.Unlock()
	if state, err := d.State(); state == Failed {
		return err
	}
	if err := errors.Join(ctx.Err(), d.Stuck()); err != nil {
		return err
	}
	return d.run(ctx, true, func() error {
		d.running.Wait()
		select {
		case <-d.failed:
			return d.err
		case <-d.stopped:
			return nil // Close has given up, and nobody reads this.
		default:
			return db.Close()
		}
	})
}

// State returns the state. If it is Full, the error says what the disk lacks:
// ErrFull, or one that wraps EMFILE or ENFILE. If it is Failed, the error is the
// first failure, a *Failure. It never blocks, and is cheap enough for
// every article.
func (d *Disk) State() (State, error) {
	select {
	case <-d.failed:
		return Failed, d.err
	default:
	}
	// If the free space cannot be read, only held writes make the disk full.
	// Filing would otherwise stop without a write having failed. At worst it
	// uses up the reserve, and is then held.
	if d.space.Load().full {
		return Full, ErrFull
	}
	if err := d.Stuck(); err != nil {
		return Full, err
	}
	return Running, nil
}

// Failed returns a channel that is closed when the disk fails. State then
// returns the error.
func (d *Disk) Failed() <-chan struct{} { return d.failed }

// Free returns the free space in bytes, at most half a second old, or the
// error that kept it from being read. It never blocks.
func (d *Disk) Free() (uint64, error) {
	s := d.space.Load()
	return s.free, s.err
}

// Held returns the number of writes being held. After a failure it counts
// those that are held for good. A commit counts too if Pebble makes it wait for
// a compaction that finds no space, and so does a flush that must be repeated.
// It never blocks.
func (d *Disk) Held() int64 {
	held := d.held.Load()
	if d.compactions.starved.Load() != nil {
		held += d.compactions.stalled.Load()
	}
	if d.flushStarved.Load() {
		held++
	}
	return held
}

// run calls fn, which waits for Pebble, and returns its error. fn is called
// in any case, because a round must end to be counted out. run returns early
// if fn may never end: when the disk fails, when ctx ends, and if unlessHeld
// is set also when writes are held. fn then goes on by itself.
func (d *Disk) run(ctx context.Context, unlessHeld bool, fn func() error) error {
	done := make(chan error, 1)
	go func() { done <- fn() }()
	tick := time.NewTicker(retryEvery)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			return err
		case <-d.failed:
			return d.err
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
			if !unlessHeld {
				continue
			}
			if err := d.Stuck(); err != nil {
				return err
			}
		}
	}
}

// Stuck returns why writes are held now, or nil if none are: the failure, or
// what the disk lacks. It never blocks.
func (d *Disk) Stuck() error {
	if d.Held() == 0 {
		return nil
	}
	select {
	case <-d.failed:
		return d.err
	default:
	}
	// Any of these is true. The one that holds an operation goes first, since
	// compactions are tried less often.
	if why := d.heldFor.Load(); d.held.Load() > 0 && why != nil {
		return *why
	}
	if why := d.compactions.starved.Load(); why != nil && d.compactions.stalled.Load() > 0 {
		return *why
	}
	return ErrFull
}

func (d *Disk) stop() { d.stopOnce.Do(func() { close(d.stopped) }) }

// fail records the first failure. op and name are for the message, if err
// does not have them.
func (d *Disk) fail(op, name string, err error) {
	d.failOnce.Do(func() {
		var path *fs.PathError
		var link *os.LinkError
		if !errors.As(err, &path) && !errors.As(err, &link) {
			err = &fs.PathError{Op: op, Path: name, Err: err}
		}
		d.err = &Failure{err}
		close(d.failed)
	})
}

// halted reports whether nothing may be written any more.
func (d *Disk) halted() bool {
	select {
	case <-d.failed:
	case <-d.stopped:
	default:
		return false
	}
	return true
}

// enter lets an operation through, or holds it for good once the disk has
// failed or the database is closed. Every write and sync begins with it.
func (d *Disk) enter() {
	if d.halted() {
		d.holdForGood()
	}
}

// holdForGood never returns. Its goroutine stays until the process ends.
func (d *Disk) holdForGood() {
	d.held.Add(1)
	select {}
}

// try makes an operation that writes, and repeats it while the disk is full or
// too many files are open.
// It returns only once the operation has succeeded. An operation that can do
// its work in part must go on where it stopped when it is repeated.
func (d *Disk) try(op, name string, attempt func() error) {
	d.enter()
	err := attempt()
	if err == nil {
		return
	}
	why := lack(op, err)
	if why == nil {
		d.fail(op, name, err)
		d.holdForGood()
	}
	// The operation counts as held until it succeeds, also while it is tried
	// again, and whatever other writes do. So the state does not flicker.
	d.heldFor.Store(&why)
	d.held.Add(1)
	for err != nil {
		select {
		case <-time.After(retryEvery):
		case <-d.failed:
			select {}
		case <-d.stopped:
			select {}
		}
		if err = attempt(); err == nil {
			break
		}
		if why := lack(op, err); why != nil {
			d.heldFor.Store(&why)
			continue
		}
		d.fail(op, name, err)
		select {}
	}
	// Space has returned. Read it first, so that the state goes from Full to
	// what is true now and not to a reading from before.
	d.readSpace()
	d.held.Add(-1)
}

// wrote counts what was written, for the next reading of the free space.
func (d *Disk) wrote(n int) {
	if d.written.Add(int64(n)) >= spaceAfter {
		d.written.Store(0)
		select {
		case d.readSoon <- struct{}{}:
		default:
		}
	}
}

func (d *Disk) readSpace() {
	d.spaceMu.Lock()
	defer d.spaceMu.Unlock()
	usage, err := d.base.GetDiskUsage(d.path)
	free := usage.AvailBytes
	full := err == nil && (free < reserve || free < enough && d.space.Load().full)
	d.space.Store(&space{free: free, err: err, full: full})
}

// watchSpace keeps the reading of the free space fresh. Only this goroutine
// waits for a filesystem that is slow to answer, not those that ask.
func (d *Disk) watchSpace() {
	tick := time.NewTicker(spaceEvery)
	defer tick.Stop()
	for {
		d.readSpace()
		select {
		case <-tick.C:
		case <-d.readSoon:
		case <-d.stopped:
			return
		}
	}
}
