package pebblefs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/sstable"
	"github.com/cockroachdb/pebble/v2/vfs"
)

// Verify checks every file of the closed database in the directory path, and
// changes none. It finds what Open finds, and reads every block of every table
// and verifies its checksum. The error wraps ErrDamaged if the database is
// damaged, and ErrInUse if another process has it open. If there is no
// database, there is nothing to check.
//
// It opens the database for reading only, to learn which tables belong to it.
// A crash can leave others behind, also unfinished ones.
func Verify(ctx context.Context, base vfs.FS, path string, opts *pebble.Options) error {
	if _, err := base.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err := checkFormat(base, path); err != nil {
		return err
	}
	opts = opts.Clone()
	opts.FS = lockFS{base}
	opts.ReadOnly = true
	opts.CacheSize = 1 << 20 // The check does not use it.
	db, err := openChecked(base, path, opts)
	if errors.Is(err, pebble.ErrDBDoesNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	err = verifyTables(ctx, base, path, opts, min(runtime.GOMAXPROCS(0), 8), nil, func() ([]uint64, error) { return Tables(db) })
	return errors.Join(err, db.Close())
}

// lockFS says clearly that the database is in use.
type lockFS struct{ vfs.FS }

func (f lockFS) Lock(name string) (io.Closer, error) {
	lock, err := f.FS.Lock(name)
	return lock, inUse(err)
}

func (f lockFS) Unwrap() vfs.FS { return f.FS }

// Tables returns the numbers of the files that hold the tables of the
// database now, in ascending order.
func Tables(db *pebble.DB) ([]uint64, error) {
	levels, err := db.SSTables()
	if err != nil {
		return nil, err
	}
	var files []uint64
	for _, level := range levels {
		for _, table := range level {
			files = append(files, uint64(table.BackingSSTNum))
		}
	}
	slices.Sort(files)
	return slices.Compact(files), nil
}

// VerifyTables reads every block of the tables that live returns, and verifies
// its checksum, while the database is in use. It rests half of the time, to
// leave the disk to others. live is called again when a file is gone, because
// a compaction may have replaced the table. The blocks are read from the files
// and do not pass through the cache.
//
// The error wraps ErrDamaged if a table is damaged or cannot be read. Once
// ctx ends, no more is read and its error is returned.
func VerifyTables(ctx context.Context, base vfs.FS, path string, opts *pebble.Options, live func() ([]uint64, error)) error {
	return verifyTables(ctx, base, path, opts, 1, &rest{since: time.Now()}, live)
}

// verifyTables uses so many workers. pause is nil unless there is one.
func verifyTables(ctx context.Context, base vfs.FS, path string, opts *pebble.Options, workers int, pause *rest, live func() ([]uint64, error)) error {
	files, err := live()
	if err != nil {
		return err
	}
	opts = opts.Clone()
	opts.EnsureDefaults() // for the filters
	reading := opts.MakeReaderOptions()

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	next := make(chan uint64)
	var all sync.WaitGroup
	for range workers {
		all.Go(func() {
			for number := range next {
				name := fmt.Sprintf("%06d.sst", number)
				err := verifyTable(ctx, base, base.PathJoin(path, name), reading, pause)
				if errors.Is(err, fs.ErrNotExist) {
					now, listErr := live()
					if listErr != nil {
						cancel(listErr)
						continue
					}
					if !slices.Contains(now, number) {
						continue
					}
				}
				switch {
				case err == nil, ctx.Err() != nil:
				case errors.Is(err, syscall.EMFILE), errors.Is(err, syscall.ENFILE):
					cancel(err) // This says nothing about the table.
				default:
					cancel(fmt.Errorf("%w: %s: %w", ErrDamaged, name, err))
				}
			}
		})
	}
	for _, number := range files {
		select {
		case next <- number:
			continue
		case <-ctx.Done():
		}
		break
	}
	close(next)
	all.Wait()
	return context.Cause(ctx)
}

func verifyTable(ctx context.Context, base vfs.FS, path string, opts sstable.ReaderOptions, pause *rest) error {
	file, err := base.Open(path, vfs.SequentialReadsOption)
	if err != nil {
		return err
	}
	table, err := sstable.NewSimpleReadable(&readAhead{File: file, ctx: ctx, pause: pause, buffer: make([]byte, 0, 256<<10)})
	if err != nil {
		return errors.Join(err, file.Close())
	}
	reader, err := sstable.NewReader(ctx, table, opts)
	if err != nil {
		return errors.Join(err, table.Close())
	}
	return errors.Join(reader.ValidateBlockChecksums(), reader.Close())
}

// rest makes pauses that are as long as the work between them.
type rest struct{ since time.Time }

// restAfter is how much work comes before a pause, at least.
const restAfter = 10 * time.Millisecond

func (r *rest) take(ctx context.Context) error {
	if r == nil {
		return nil
	}
	worked := time.Since(r.since)
	if worked < restAfter {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(worked):
	}
	r.since = time.Now()
	return nil
}

// readAhead reads a table in larger pieces than its blocks, which follow each
// other, and stops when ctx ends. It is for one goroutine.
type readAhead struct {
	vfs.File
	ctx    context.Context
	pause  *rest
	buffer []byte
	offset int64 // of buffer in the file
}

func (r *readAhead) ReadAt(p []byte, offset int64) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if len(p) > cap(r.buffer) {
		return r.File.ReadAt(p, offset)
	}
	if offset < r.offset || offset+int64(len(p)) > r.offset+int64(len(r.buffer)) {
		if err := r.pause.take(r.ctx); err != nil {
			return 0, err
		}
		n, err := r.File.ReadAt(r.buffer[:cap(r.buffer)], offset)
		r.buffer, r.offset = r.buffer[:n], offset
		if n < len(p) {
			return copy(p, r.buffer), err
		}
	}
	return copy(p, r.buffer[offset-r.offset:]), nil
}
