package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// MaxJournalEntries is how many entries the journal holds. The oldest go first.
const MaxJournalEntries = 10_000

// JournalEntry is a change of the site, or an attempt at one.
type JournalEntry struct {
	// ID rises from entry to entry. AddJournalEntry gives it.
	ID     int64
	At     time.Time
	By     string
	Action string
	// About has the first things that the change is about, and AboutCount the
	// number of all.
	About      []string
	AboutCount int
	Details    string
	// Error is why the change failed, and empty if it did not.
	Error string
}

// JournalFilter chooses entries of the journal. An empty By or About takes all.
type JournalFilter struct {
	By string
	// About is one of the things that an entry names.
	About string
	Limit int
}

// AddJournalEntry adds an entry to the journal, and drops the oldest if there are
// more than MaxJournalEntries.
func (s *Store) AddJournalEntry(ctx context.Context, entry JournalEntry) error {
	about, err := jsonNames(entry.About)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx,
		"INSERT INTO journal (at, by, action, about, about_count, details, error) VALUES (?, ?, ?, ?, ?, ?, ?)",
		entry.At.UnixNano(), entry.By, entry.Action, about, entry.AboutCount, entry.Details, entry.Error)
	if err != nil {
		return err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM journal WHERE id <= ?", id-MaxJournalEntries); err != nil {
		return err
	}
	return tx.Commit()
}

// Journal lists the entries that filter chooses, the latest first.
func (s *Store) Journal(ctx context.Context, filter JournalFilter) ([]JournalEntry, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, at, by, action, about, about_count, details, error FROM journal
WHERE (?1 = '' OR by = ?1) AND (?2 = '' OR EXISTS (SELECT 1 FROM json_each(about) WHERE value = ?2))
ORDER BY id DESC LIMIT ?3`, filter.By, filter.About, filter.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []JournalEntry
	for rows.Next() {
		var entry JournalEntry
		var at int64
		var about string
		if err := rows.Scan(&entry.ID, &at, &entry.By, &entry.Action, &about, &entry.AboutCount, &entry.Details, &entry.Error); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(about), &entry.About); err != nil {
			return nil, fmt.Errorf("journal entry %d: %w", entry.ID, err)
		}
		entry.At = time.Unix(0, at)
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}
