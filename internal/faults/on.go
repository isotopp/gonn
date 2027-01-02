//go:build gonnfaults

package faults

import (
	"crypto/x509"
	"database/sql/driver"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/disksync"
	"github.com/isotopp/gonn/internal/keysource"
)

// holdPoll is how often a held sync looks at the fault file again.
const holdPoll = 5 * time.Millisecond

// Set is the fault hooks of a site, read from its fault file. Its methods
// are safe for concurrent use.
type Set struct {
	path string

	mu     sync.Mutex
	info   os.FileInfo // of the file last read; nil if it was missing
	faults *faults

	hashes  atomic.Int64 // password hashes started
	sampled atomic.Int64 // the number of "samples" that a sample was last taken for
}

// faults is one reading of the fault file.
type faults struct {
	syncs  map[string]syncFault
	writes map[string]syscall.Errno
	space  map[string]uint64
	hash   hashFault
	// samples is the number of the line "samples", or 0 without one.
	samples int64
	// keys is the server of the line "keys".
	keys keysource.Fetcher
}

// hashFault holds or slows each password hash.
type hashFault struct {
	hold bool
	slow time.Duration
}

// syncFault holds a store's syncs, or fails them with errno.
type syncFault struct {
	hold  bool
	errno syscall.Errno
}

var errnos = map[string]syscall.Errno{
	"ENOSPC": syscall.ENOSPC,
	"EDQUOT": syscall.EDQUOT,
	"EIO":    syscall.EIO,
	"EROFS":  syscall.EROFS,
}

func errnoName(errno syscall.Errno) string {
	for name, e := range errnos {
		if e == errno {
			return name
		}
	}
	return errno.Error()
}

// Open returns the hooks of the site in siteDir, which follow its fault
// file. It logs that the hooks are compiled in.
func Open(siteDir string) *Set {
	s := &Set{path: filepath.Join(siteDir, FileName), faults: &faults{}}
	slog.Warn("fault hooks enabled", "file", s.path)
	return s
}

// current returns the faults the file sets now, rereading it if it changed.
func (s *Set) current() *faults {
	s.mu.Lock()
	defer s.mu.Unlock()
	info, err := os.Stat(s.path)
	if err != nil {
		info = nil
	}
	if sameVersion(s.info, info) {
		return s.faults
	}
	s.info, s.faults = info, &faults{}
	if info == nil {
		return s.faults
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		slog.Warn("fault file unreadable", "file", s.path, "error", err)
		return s.faults
	}
	s.faults = parse(s.path, string(data))
	return s.faults
}

func sameVersion(a, b os.FileInfo) bool {
	if a == nil || b == nil {
		return a == b
	}
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func parse(path, text string) *faults {
	f := &faults{syncs: map[string]syncFault{}, writes: map[string]syscall.Errno{}, space: map[string]uint64{}}
	for n, line := range strings.Split(text, "\n") {
		line, _, _ = strings.Cut(line, "#")
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if err := f.add(fields); err != nil {
			slog.Warn("fault file line ignored", "file", path, "line", n+1, "error", err)
		}
	}
	return f
}

func (f *faults) add(fields []string) error {
	if fields[0] == "hash" {
		return f.addHash(fields[1:])
	}
	if fields[0] == "samples" {
		n, err := strconv.ParseInt(strings.Join(fields[1:], " "), 10, 64)
		if err != nil || n < 1 {
			return fmt.Errorf("samples: want a positive number")
		}
		f.samples = n
		return nil
	}
	if fields[0] == "keys" {
		return f.addKeys(fields[1:])
	}
	if len(fields) < 3 {
		return fmt.Errorf("%q: want a kind, a store and a value", strings.Join(fields, " "))
	}
	kind, store, args := fields[0], fields[1], fields[2:]
	if !validStore(store) {
		return fmt.Errorf("unknown store %q", store)
	}
	switch kind {
	case "sync":
		switch {
		case args[0] == "hold" && len(args) == 1:
			f.syncs[store] = syncFault{hold: true}
		case args[0] == "fail" && len(args) == 1:
			f.syncs[store] = syncFault{errno: syscall.EIO}
		case args[0] == "fail" && len(args) == 2 && errnos[args[1]] != 0:
			f.syncs[store] = syncFault{errno: errnos[args[1]]}
		default:
			return fmt.Errorf("sync %s: want hold, or fail with an optional errno", store)
		}
	case "write":
		if len(args) != 1 || errnos[args[0]] == 0 {
			return fmt.Errorf("write %s: want one of ENOSPC, EDQUOT, EIO and EROFS", store)
		}
		f.writes[store] = errnos[args[0]]
	case "space":
		bytes, err := strconv.ParseUint(args[0], 10, 64)
		if len(args) != 1 || err != nil {
			return fmt.Errorf("space %s: want a number of bytes", store)
		}
		f.space[store] = bytes
	default:
		return fmt.Errorf("unknown fault %q", kind)
	}
	return nil
}

func (f *faults) addHash(args []string) error {
	switch {
	case len(args) == 1 && args[0] == "hold":
		f.hash = hashFault{hold: true}
	case len(args) == 2 && args[0] == "slow":
		slow, err := time.ParseDuration(args[1])
		if err != nil || slow <= 0 {
			return fmt.Errorf("hash slow: want a positive duration, not %q", args[1])
		}
		f.hash = hashFault{slow: slow}
	default:
		return fmt.Errorf("hash: want hold, or slow with a duration")
	}
	return nil
}

func (f *faults) addKeys(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("keys: want an address and a file")
	}
	certificate, err := os.ReadFile(args[1])
	if err != nil {
		return fmt.Errorf("keys: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(certificate) {
		return fmt.Errorf("keys: %s has no certificate", args[1])
	}
	f.keys = keysource.Fetcher{Roots: roots, Addresses: map[string]string{keysource.ISC: args[0] + "/isc", keysource.Dana: args[0] + "/dana"}}
	return nil
}

func validStore(store string) bool {
	kind, _ := admissionstate.ParseStore(store)
	return kind != admissionstate.StoreUnknown
}

// FileSync returns the file sync for the store "metadata" or
// "queue:<peer>": the platform's data sync, unless a fault holds or fails
// the store's syncs.
func (s *Set) FileSync(store string) func(*os.File) error {
	return func(file *os.File) error {
		return s.sync(file, func(f *faults) (syncFault, bool) {
			fault, ok := f.syncs[store]
			return fault, ok
		})
	}
}

// StoreSync returns what the article store calls with the name of a file
// before it syncs it: it waits or fails while a fault holds or fails the
// store's syncs.
func (s *Set) StoreSync(store string) func(string) error {
	return func(file string) error {
		return s.await(file, func(f *faults) (syncFault, bool) {
			fault, ok := f.syncs[store]
			return fault, ok
		})
	}
}

// StoreWrite returns what the article store or a peer queue calls with the name
// of a file before it writes to it. While a write fault is set for the store, it returns
// the error that the write fails with.
func (s *Set) StoreWrite(store string) func(string) error {
	return func(file string) error {
		if errno := s.writeFault(store); errno != 0 {
			return &os.PathError{Op: "write", Path: file, Err: fmt.Errorf("injected %s: %w", errnoName(errno), errno)}
		}
		return nil
	}
}

// StoreSpace returns what the article store asks for its free space: FreeSpace
// for the store.
func (s *Set) StoreSpace(store string) func(string) (uint64, error) {
	return func(path string) (uint64, error) { return s.FreeSpace(store, path) }
}

// CycbuffSync returns the file sync for the cycbuffs in dir, the storage
// directory. A fault on "cycbuff:<name>" applies to the file that is
// dir/<name>.cycbuff, under whatever name the buffer was opened.
func (s *Set) CycbuffSync(dir string) func(*os.File) error {
	return func(file *os.File) error {
		return s.sync(file, func(f *faults) (syncFault, bool) {
			return cycbuffFault(f.syncs, dir, file)
		})
	}
}

// CycbuffWrite returns the article write for the cycbuffs in dir, the
// storage directory: os.File.WriteAt, unless a write fault on
// "cycbuff:<name>" is set for the file that is dir/<name>.cycbuff. Then the
// write writes nothing and fails as WriteAt would, with the fault's errno.
func (s *Set) CycbuffWrite(dir string) func(*os.File, []byte, int64) (int, error) {
	return func(file *os.File, p []byte, offset int64) (int, error) {
		if errno, ok := cycbuffFault(s.current().writes, dir, file); ok {
			return 0, &os.PathError{Op: "write", Path: file.Name(), Err: errno}
		}
		return file.WriteAt(p, offset)
	}
}

// cycbuffFault returns the fault in byStore of the cycbuff that file is:
// the fault of "cycbuff:<name>" where dir/<name>.cycbuff is the same file.
func cycbuffFault[F any](byStore map[string]F, dir string, file *os.File) (F, bool) {
	var info os.FileInfo
	for store, fault := range byStore {
		kind, name := admissionstate.ParseStore(store)
		if kind != admissionstate.StoreCycbuff {
			continue
		}
		if info == nil {
			var err error
			if info, err = file.Stat(); err != nil {
				break
			}
		}
		if other, err := os.Stat(filepath.Join(dir, name+".cycbuff")); err == nil && os.SameFile(info, other) {
			return fault, true
		}
	}
	var none F
	return none, false
}

// sync waits while find reports a hold, fails as os.File.Sync would if it
// reports a failure, and otherwise syncs the file. A hold logs "sync held
// file=<path>" once, so tests can see that a sync is waiting.
func (s *Set) sync(file *os.File, find func(*faults) (syncFault, bool)) error {
	if err := s.await(file.Name(), find); err != nil {
		return err
	}
	return disksync.Data(file)
}

// await is sync without the sync itself, for the file of that name.
func (s *Set) await(file string, find func(*faults) (syncFault, bool)) error {
	for held := false; ; held = true {
		fault, ok := find(s.current())
		switch {
		case !ok:
			return nil
		case fault.hold:
			if !held {
				slog.Info("sync held", "file", file)
			}
			time.Sleep(holdPoll)
		default:
			return &os.PathError{Op: "sync", Path: file, Err: fault.errno}
		}
	}
}

// writeFault returns the errno that writes to store fail with, or 0.
func (s *Set) writeFault(store string) syscall.Errno {
	return s.current().writes[store]
}

// Connector returns a wrapper for the connector of the database store,
// "metadata". While a write fault is set for the store,
// a commit that changed rows, and a statement outside a transaction that
// changes rows, are rolled back and fail with the error real SQLite would
// return (see writeError).
func (s *Set) Connector(store string) func(driver.Connector) driver.Connector {
	return func(base driver.Connector) driver.Connector {
		return &connector{base: base, set: s, store: store}
	}
}

// FreeSpace returns the bytes an unprivileged user may still write on the
// filesystem holding path, which belongs to store, or the bytes a space
// fault sets for store.
func (s *Set) FreeSpace(store, path string) (uint64, error) {
	if bytes, ok := s.current().space[store]; ok {
		return bytes, nil
	}
	return available(path)
}

// PasswordHash returns the hook that password.Verify calls before each
// hash. It counts the hash and logs "password hash started count=<n>", so
// tests can count hashes and see that one is running. Then it waits while a
// "hash hold" fault is set, or sleeps for a "hash slow" fault's duration.
func (s *Set) PasswordHash() func() {
	return func() {
		slog.Info("password hash started", "count", s.hashes.Add(1))
		for {
			fault := s.current().hash
			switch {
			case fault.hold:
				time.Sleep(holdPoll)
			case fault.slow > 0:
				time.Sleep(fault.slow)
				return
			default:
				return
			}
		}
	}
}

// SampleTimer returns the timer for the samples of the history of metrics. By itself it
// goes by the clock, and while a "samples" line is set, each time its number changes.
// So a test need not wait for a minute, and no sample comes between that of the test and
// the question for it.
func (s *Set) SampleTimer() func(time.Duration) (<-chan time.Time, func()) {
	return func(wait time.Duration) (<-chan time.Time, func()) {
		due, done := make(chan time.Time, 1), make(chan struct{})
		go func() {
			look := time.NewTicker(holdPoll)
			defer look.Stop()
			end := time.Now().Add(wait)
			for {
				select {
				case <-done:
					return
				case now := <-look.C:
					n := s.current().samples
					if n == 0 && now.Before(end) || n != 0 && s.sampled.Load() == n {
						continue
					}
					s.sampled.Store(n)
					due <- now
					return
				}
			}
		}()
		return due, func() { close(done) }
	}
}

// KeySource returns what fetches the published keys: from the server of a "keys"
// line, or from where they are.
func (s *Set) KeySource() func() keysource.Fetcher {
	return func() keysource.Fetcher { return s.current().keys }
}
