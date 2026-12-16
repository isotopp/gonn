package readerapi

import (
	"context"
	"sync"
)

// turns lets the calls of one account that must not overlap come one after
// the other. Other accounts do not wait. The zero value is ready for use.
type turns struct {
	// accounts has a channel for each account that ever took a turn, with a
	// place for the one whose turn it is. They are small and are kept.
	accounts sync.Map
}

// take waits for the account's turn, or for the end of ctx. The caller calls
// done at the end of its turn.
func (t *turns) take(ctx context.Context, accountID string) (done func(), err error) {
	turn, known := t.accounts.Load(accountID)
	if !known {
		turn, _ = t.accounts.LoadOrStore(accountID, make(chan struct{}, 1))
	}
	place := turn.(chan struct{})
	select {
	case place <- struct{}{}:
		return func() { <-place }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
