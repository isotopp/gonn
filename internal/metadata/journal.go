package metadata

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"time"
)

// JournalKind is what sort of thing an entry of the journal is about.
type JournalKind string

const (
	// ChangeEntry is a change or a check that somebody asked for, or an attempt at one.
	ChangeEntry JournalKind = "change"
	// OwnEntry is what gonn did without being asked.
	OwnEntry JournalKind = "own"
	// LoginEntry is a login, or the end of one.
	LoginEntry JournalKind = "login"
	// FailedLoginEntry has the failed logins from one address in an hour.
	FailedLoginEntry JournalKind = "failed-login"
)

// MaxJournalEntries is how many changes the journal holds, and as many of what gonn did
// itself.
const MaxJournalEntries = 10_000

// JournalAge is how long the journal keeps logins and failed logins.
const JournalAge = 90 * 24 * time.Hour

// journalLimits has every kind, with how many entries of it there are at most and how old
// they get, or 0 for any age. The oldest go first, and only those of the same kind: what a
// stranger can cause pushes no change out.
var journalLimits = map[JournalKind]struct {
	entries int
	age     time.Duration
}{
	ChangeEntry:      {entries: MaxJournalEntries},
	OwnEntry:         {entries: MaxJournalEntries},
	LoginEntry:       {entries: 20_000, age: JournalAge},
	FailedLoginEntry: {entries: 10_000, age: JournalAge},
}

// ReaderAddressAge is how long the journal keeps where a reader logged in from.
const ReaderAddressAge = 30 * 24 * time.Hour

// The services where readers log in, as an entry names them. An address of any of them can be
// that of a reader.
const (
	ReaderService    = "reader" // NNTP
	WebReaderService = "web-reader"
)

// TransitService is where peers log in over NNTP. A newsreader that does not send MODE
// READER comes there too.
const TransitService = "transit"

// JournalEntry is something that happened to the site, such as a change or an attempt at
// one.
type JournalEntry struct {
	// ID rises from entry to entry. AddJournalEntry gives it.
	ID int64
	// Kind is ChangeEntry if it is empty.
	Kind JournalKind
	At   time.Time
	By   string
	// User is who ran the command, if By stands for a command. Nobody has checked it.
	User   string
	Action string
	// About has the first things that the change is about, and AboutCount the
	// number of all.
	About      []string
	AboutCount int
	Details    string
	// Error is why the change failed, and empty if it did not.
	Error string
	// Old and New are what a change replaced, and with what, if that is known.
	Old, New string
	// Service is where somebody logged in, and Address where from.
	Service, Address string
	// Count is how many logins the entry stands for, and Until the time of the last. At is
	// that of the first.
	Count int
	Until time.Time
}

// JournalFilter chooses entries of the journal. A field with its zero value takes
// all, but for Limit.
type JournalFilter struct {
	// Kinds are those of the entries.
	Kinds []JournalKind
	// By takes the entries of a command also with its user, as in "command (alice)".
	By     string
	Action string
	// About is one of the things that an entry names.
	About string
	// Since is the first time, and Until the first one after the last.
	Since, Until time.Time
	// Before takes the entries with a lower ID, which are those that follow in the
	// list. Entries that are added meanwhile do not move them, as they would with a
	// number of entries to skip.
	Before int64
	Limit  int
}

// nanoseconds is t as the journal has it. A time that 64 bits do not reach is the
// first or last that they do.
func nanoseconds(t time.Time) int64 {
	switch {
	case t.Before(time.Unix(0, math.MinInt64)):
		return math.MinInt64
	case t.After(time.Unix(0, math.MaxInt64)):
		return math.MaxInt64
	}
	return t.UnixNano()
}

// AddJournalEntry adds an entry to the journal, and drops the oldest of its kind if there
// are too many.
func (s *Store) AddJournalEntry(ctx context.Context, entry JournalEntry) error {
	if entry.Kind == "" {
		entry.Kind = ChangeEntry
	}
	limits, known := journalLimits[entry.Kind]
	if !known {
		return fmt.Errorf("the journal has no entries of the kind %q", entry.Kind)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := insertJournalEntry(ctx, tx, entry); err != nil {
		return err
	}
	if err := trimJournal(ctx, tx, entry.Kind, limits.entries); err != nil {
		return err
	}
	return tx.Commit()
}

func insertJournalEntry(ctx context.Context, tx *sql.Tx, entry JournalEntry) (id int64, err error) {
	about, err := jsonNames(entry.About)
	if err != nil {
		return 0, err
	}
	result, err := tx.ExecContext(ctx, `
INSERT INTO journal (kind, at, by, user, action, about, about_count, details, error, old, new, service, address, count, until)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.Kind, entry.At.UnixNano(), entry.By, entry.User, entry.Action, about, entry.AboutCount, entry.Details, entry.Error,
		entry.Old, entry.New, entry.Service, entry.Address, entry.Count, untilOf(entry))
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func untilOf(entry JournalEntry) int64 {
	if entry.Until.IsZero() {
		return 0
	}
	return entry.Until.UnixNano()
}

// trimJournal drops the oldest entries of a kind if there are too many. The index has all
// that it reads.
func trimJournal(ctx context.Context, tx *sql.Tx, kind JournalKind, entries int) error {
	_, err := tx.ExecContext(ctx, `
DELETE FROM journal WHERE kind = ?1 AND id <= (SELECT id FROM journal WHERE kind = ?1 ORDER BY id DESC LIMIT 1 OFFSET ?2)`, kind, entries)
	return err
}

// PutFailedLogins writes entries about failed logins, all or none. One with an ID replaces
// what it said before. The others are new, and get their ID.
func (s *Store) PutFailedLogins(ctx context.Context, entries []*JournalEntry) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ids := make([]int64, len(entries))
	for i, entry := range entries {
		entry.Kind = FailedLoginEntry
		if ids[i] = entry.ID; entry.ID != 0 {
			about, err := jsonNames(entry.About)
			if err != nil {
				return err
			}
			result, err := tx.ExecContext(ctx, `
UPDATE journal SET about = ?, about_count = ?, details = ?, address = ?, count = ?, until = ? WHERE id = ? AND kind = ?`,
				about, entry.AboutCount, entry.Details, entry.Address, entry.Count, untilOf(*entry), entry.ID, entry.Kind)
			if err != nil {
				return err
			}
			if changed, err := result.RowsAffected(); err != nil || changed != 0 {
				if err != nil {
					return err
				}
				continue
			}
			// It was among the oldest, and went.
		}
		if ids[i], err = insertJournalEntry(ctx, tx, *entry); err != nil {
			return err
		}
	}
	if err := trimJournal(ctx, tx, FailedLoginEntry, journalLimits[FailedLoginEntry].entries); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for i, entry := range entries {
		entry.ID = ids[i]
	}
	return nil
}

// ForgetReaderLogins deletes the logins of a reader whose account is gone. From the failed
// logins for the name, it takes the name and the address: they stand for others too.
func (s *Store) ForgetReaderLogins(ctx context.Context, name string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
DELETE FROM journal WHERE kind = ? AND service = ? AND EXISTS (SELECT 1 FROM json_each(about) WHERE value = ?)`,
		LoginEntry, WebReaderService, name); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE journal SET address = '', about_count = about_count - 1, about = (SELECT json_group_array(value) FROM json_each(about) WHERE value <> ?1)
WHERE kind = ?2 AND service IN (?3, ?4) AND EXISTS (SELECT 1 FROM json_each(about) WHERE value = ?1)`,
		name, FailedLoginEntry, ReaderService, WebReaderService); err != nil {
		return err
	}
	return tx.Commit()
}

// ReaderLoginNames lists the readers whose logins or failed logins the journal has.
func (s *Store) ReaderLoginNames(ctx context.Context) (names []string, err error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT DISTINCT value FROM journal, json_each(about) WHERE kind IN (?, ?) AND service IN (?, ?) ORDER BY value`,
		LoginEntry, FailedLoginEntry, ReaderService, WebReaderService)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

// ExpireJournal deletes the entries that are too old for their kind, and before that the
// addresses of readers. A failed login of a peer keeps its address only if it names the peer:
// else it can be that of a reader whose newsreader does not send MODE READER.
func (s *Store) ExpireJournal(ctx context.Context, now time.Time) error {
	for kind, limits := range journalLimits {
		if limits.age == 0 {
			continue
		}
		if _, err := s.db.ExecContext(ctx, "DELETE FROM journal WHERE kind = ? AND max(at, until) < ?", kind, now.Add(-limits.age).UnixNano()); err != nil {
			return err
		}
	}
	_, err := s.db.ExecContext(ctx, `
UPDATE journal SET address = '' WHERE kind IN (?1, ?2) AND address <> '' AND max(at, until) < ?6
	AND (service IN (?3, ?4) OR kind = ?2 AND service = ?5 AND about_count = 0)`,
		LoginEntry, FailedLoginEntry, ReaderService, WebReaderService, TransitService, now.Add(-ReaderAddressAge).UnixNano())
	return err
}

// Journal lists the entries that filter chooses, the latest first.
func (s *Store) Journal(ctx context.Context, filter JournalFilter) ([]JournalEntry, error) {
	until, before := int64(math.MaxInt64), int64(math.MaxInt64)
	if !filter.Until.IsZero() {
		until = nanoseconds(filter.Until)
	}
	if filter.Before != 0 {
		before = filter.Before
	}
	kinds, err := json.Marshal(append([]JournalKind{}, filter.Kinds...))
	if err != nil {
		return nil, err
	}
	// An entry with several logins is of all the time from its first to its last.
	rows, err := s.db.QueryContext(ctx, `
SELECT id, kind, at, by, user, action, about, about_count, details, error, old, new, service, address, count, until FROM journal
WHERE (?1 = '' OR by = ?1 OR user <> '' AND by || ' (' || user || ')' = ?1) AND (?2 = '' OR EXISTS (SELECT 1 FROM json_each(about) WHERE value = ?2))
	AND (?3 = '' OR action = ?3) AND max(at, until) >= ?4 AND at < ?5 AND id < ?6
	AND (?8 = '[]' OR kind IN (SELECT value FROM json_each(?8)))
ORDER BY id DESC LIMIT ?7`, filter.By, filter.About, filter.Action, nanoseconds(filter.Since), until, before, filter.Limit, string(kinds))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []JournalEntry
	for rows.Next() {
		var entry JournalEntry
		var at, until int64
		var about string
		if err := rows.Scan(&entry.ID, &entry.Kind, &at, &entry.By, &entry.User, &entry.Action, &about, &entry.AboutCount, &entry.Details, &entry.Error,
			&entry.Old, &entry.New, &entry.Service, &entry.Address, &entry.Count, &until); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(about), &entry.About); err != nil {
			return nil, fmt.Errorf("journal entry %d: %w", entry.ID, err)
		}
		entry.At = time.Unix(0, at)
		if until != 0 {
			entry.Until = time.Unix(0, until)
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}
