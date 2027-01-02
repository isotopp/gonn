package articles

import (
	"context"
	"errors"
	"fmt"

	"github.com/cockroachdb/pebble/v2/vfs"

	"github.com/isotopp/gonn/internal/pebblefs"
)

// ErrDamaged marks the error for a store with damaged files. Open returns it
// for damage in the log or in the manifest, the list of tables. Verify and
// Store.Check also find damage in the tables.
var ErrDamaged = pebblefs.ErrDamaged

// ErrInUse marks the error for a store that another process has open.
var ErrInUse = pebblefs.ErrInUse

// Verify reads all files of the closed store in the directory path, and
// verifies the checksum of every block. It changes no file. If there is no
// store, there is nothing to verify. options are those of Open.
func Verify(ctx context.Context, path string, options Options) error {
	return verify(ctx, vfs.Default, path, options)
}

func verify(ctx context.Context, base vfs.FS, path string, options Options) error {
	// This store is never opened. Only its options are needed.
	if err := pebblefs.Verify(ctx, options.Faults.wrap(base), path, new(Store).pebbleOptions(options)); err != nil {
		return fmt.Errorf("check article store %q: %w", path, err)
	}
	return nil
}

// Check reads every block of the store's tables from the disk and verifies its
// checksum, while the store is in use. Filing goes on. Damage makes the store
// Failed, and the error then wraps ErrDamaged.
//
// It rests half of the time, to leave the disk to others. It does not read the
// log and the manifest, which are being written: the store has in memory what
// they hold, and the next start checks them.
func (s *Store) Check(ctx context.Context) error {
	tables := func() ([]uint64, error) {
		s.reading.RLock()
		defer s.reading.RUnlock()
		if s.closed.Load() {
			return nil, ErrClosed
		}
		return pebblefs.Tables(s.db)
	}
	err := pebblefs.VerifyTables(ctx, s.base, s.path, s.pebbleOptions(Options{}), tables)
	if err == nil {
		return nil
	}
	err = fmt.Errorf("check article store %q: %w", s.path, err)
	if errors.Is(err, ErrDamaged) {
		s.markDamaged(err)
	}
	return err
}

// markDamaged makes the store Failed. The first reason is kept.
func (s *Store) markDamaged(reason error) {
	failure := error(&pebblefs.Failure{Err: reason})
	s.damage.CompareAndSwap(nil, &failure)
}
