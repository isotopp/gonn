package queue

import (
	"context"
	"slices"
	"time"
)

// Take returns up to limit entries that are due and newer than cutoff, newest
// first. They are the caller's alone until it settles, defers or releases them.
//
// Settle and Defer release an entry only after their commit, and Take holds the
// lock from its read until it has left out what is taken. So a read that did
// not see the commit still finds the entry taken. Entries are taken by
// Message-ID: should one vanish from the queue meanwhile and the article be
// queued anew, the new entry waits too.
func (s *Store) Take(ctx context.Context, now, cutoff time.Time, limit int) ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// What is taken is still queued, and must not hide what is not.
	entries, err := s.NewestEligible(ctx, cutoff, now, limit+len(s.taken))
	if err != nil {
		return nil, err
	}
	entries = slices.DeleteFunc(entries, func(entry Entry) bool {
		_, taken := s.taken[entry.MessageID]
		return taken
	})
	entries = entries[:min(len(entries), limit)]
	for _, entry := range entries {
		s.taken[entry.MessageID] = struct{}{}
	}
	return entries, nil
}

// Settle removes entries that are done with, in one transaction. A stale entry
// cannot remove a newer instance of the same Message-ID. After an error the
// entries stay taken.
func (s *Store) Settle(ctx context.Context, entries []Entry) error {
	if _, err := s.removeEntries(ctx, entries); err != nil {
		return err
	}
	s.Release(entries)
	return nil
}

// Release gives back entries that were not offered. They are next in line
// again.
func (s *Store) Release(entries []Entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, entry := range entries {
		delete(s.taken, entry.MessageID)
	}
}
