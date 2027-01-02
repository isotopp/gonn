//go:build !gonnfaults

package faults

import (
	"database/sql/driver"
	"os"
	"time"

	"github.com/isotopp/gonn/internal/keysource"
)

// Set is the fault hooks of a site. Without the gonnfaults tag it has none.
type Set struct{}

// Open returns the hooks of the site in siteDir. Without the gonnfaults tag
// it ignores the fault file.
func Open(string) *Set { return nil }

// FileSync returns nil: the store keeps its own file sync.
func (*Set) FileSync(string) func(*os.File) error { return nil }

// StoreSync returns nil: the article store syncs undisturbed.
func (*Set) StoreSync(string) func(string) error { return nil }

// StoreWrite returns nil: the store writes undisturbed.
func (*Set) StoreWrite(string) func(string) error { return nil }

// StoreSpace returns nil: the article store asks the filesystem itself.
func (*Set) StoreSpace(string) func(string) (uint64, error) { return nil }

// CycbuffSync returns nil: the cycbuffs keep their own file sync.
func (*Set) CycbuffSync(string) func(*os.File) error { return nil }

// CycbuffWrite returns nil: the cycbuffs keep their own article writes.
func (*Set) CycbuffWrite(string) func(*os.File, []byte, int64) (int, error) { return nil }

// Connector returns nil: the store opens its database directly.
func (*Set) Connector(string) func(driver.Connector) driver.Connector { return nil }

// PasswordHash returns nil: password hashes are neither counted nor slowed.
func (*Set) PasswordHash() func() { return nil }

// SampleTimer returns nil: the history of metrics takes its samples by the clock.
func (*Set) SampleTimer() func(time.Duration) (<-chan time.Time, func()) { return nil }

// KeySource returns nil: the published keys are fetched from where they are.
func (*Set) KeySource() func() keysource.Fetcher { return nil }

// FreeSpace returns the bytes an unprivileged user may still write on the
// filesystem holding path, which belongs to store.
func (*Set) FreeSpace(_, path string) (uint64, error) { return available(path) }
