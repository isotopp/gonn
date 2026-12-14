// Package admissionstate sorts storage errors into temporary and permanent
// failures, and keeps the site's admission state: whether gonn takes new
// articles, and if not, why (US-05 and US-06 of the durability epic).
//
// # Classification
//
// Classify looks at the errno first, where the error carries one: a
// cycbuff write, a file sync, and the injected faults of a gonnfaults
// build all do. ENOSPC and EDQUOT are temporary: the write did not happen,
// and it can succeed once space returns. EIO and EROFS are permanent: the
// disk can no longer be trusted. Without an errno it looks at the SQLite
// result code, which is all that modernc.org/sqlite returns for a failed
// write: SQLITE_FULL is temporary, and the SQLITE_IOERR and
// SQLITE_READONLY families are permanent.
//
// SQLite reports a write that fails with EDQUOT, EIO or EROFS alike, as
// SQLITE_IOERR_WRITE, and modernc.org/sqlite does not expose the errno
// behind it. So a quota exhausted under a database counts as permanent:
// treating SQLITE_IOERR_WRITE as temporary would keep gonn writing to a
// failing disk.
//
// A failed sync is permanent whatever its error, because the kernel may
// already have dropped the pages it could not write. Callers report it
// with StoreFailed without classifying it.
package admissionstate

import (
	"errors"
	"syscall"
)

// Kind is how a storage error counts.
type Kind int

const (
	// Unclassified is any other error, or no error.
	Unclassified Kind = iota
	// Temporary is a write that failed for lack of space. It wrote
	// nothing, and the same write can succeed later.
	Temporary
	// Permanent is a write to a store that can no longer be trusted.
	Permanent
)

func (k Kind) String() string {
	switch k {
	case Temporary:
		return "temporary"
	case Permanent:
		return "permanent"
	default:
		return "unclassified"
	}
}

// SQLite result codes. An extended code keeps its primary code in the
// low byte.
const (
	sqliteReadOnly = 8
	sqliteIOErr    = 10
	sqliteCorrupt  = 11
	sqliteFull     = 13
	sqliteNotADB   = 26
)

// Classify returns how err counts: by its errno where it has one,
// otherwise by its SQLite result code.
func Classify(err error) Kind {
	if err == nil {
		return Unclassified
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case syscall.ENOSPC, syscall.EDQUOT:
			return Temporary
		case syscall.EIO, syscall.EROFS:
			return Permanent
		}
	}
	var coded interface{ Code() int }
	if errors.As(err, &coded) {
		switch code := coded.Code(); {
		case code == sqliteFull:
			return Temporary
		case code&0xff == sqliteIOErr, code&0xff == sqliteReadOnly,
			code&0xff == sqliteCorrupt, code == sqliteNotADB:
			return Permanent
		}
	}
	return Unclassified
}

// databaseErrors returns the errors joined in err, each with its context,
// that carry an SQLite result code.
func databaseErrors(err error) []error {
	if err == nil {
		return nil
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		var found []error
		for _, e := range joined.Unwrap() {
			found = append(found, databaseErrors(e)...)
		}
		return found
	}
	var coded interface{ Code() int }
	if errors.As(err, &coded) {
		return []error{err}
	}
	return nil
}
