package metadata

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// maxCheckProblems is the most problems QuickCheck reports. SQLite stops
// the check once it has found this many.
const maxCheckProblems = 10

// ErrDamaged marks the error QuickCheck returns when the database's pages
// are damaged.
var ErrDamaged = errors.New("database disk image is malformed")

// QuickCheck reads every page of the database and checks its structure
// with PRAGMA quick_check, which skips only the comparison of each index
// with its table. SQLite finds damaged table pages only when a statement
// reads them, so a database whose header and schema are intact opens even
// when its tables are damaged; this is how to find out. It reads the whole
// file, so it takes longer as the database grows. It returns nil for a
// sound database, and an error that wraps ErrDamaged, listing up to
// maxCheckProblems problems, for a damaged one. Any other error means the
// check could not run.
func (s *Store) QuickCheck(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf("PRAGMA quick_check(%d)", maxCheckProblems))
	if err != nil {
		return s.checkFailed(err)
	}
	defer rows.Close()
	var problems []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return s.checkFailed(err)
		}
		if line != "ok" {
			problems = append(problems, line)
		}
	}
	if err := rows.Err(); err != nil {
		return s.checkFailed(err)
	}
	if len(problems) > 0 {
		return fmt.Errorf("metadata database %q: %w: %s", s.path, ErrDamaged, strings.Join(problems, "; "))
	}
	return nil
}

// checkFailed is the error of a check that stopped. SQLite stops the check
// itself with SQLITE_CORRUPT or SQLITE_NOTADB when it cannot read the
// damaged pages at all, and that is damage too.
func (s *Store) checkFailed(err error) error {
	var coded interface{ Code() int }
	if errors.As(err, &coded) {
		if code := coded.Code(); code&0xff == 11 || code == 26 {
			return fmt.Errorf("metadata database %q: %w: %w", s.path, ErrDamaged, err)
		}
	}
	return fmt.Errorf("check metadata database %q: %w", s.path, err)
}
