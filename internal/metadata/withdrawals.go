package metadata

import (
	"context"

	"gonn/internal/spool"
)

// filing is the transaction for an article and its associated withdrawals.
type filing struct {
	ctx context.Context
	tx  writeTx
}

// Token looks up an available body locator within the filing transaction.
func (f *filing) Token(id string) (spool.Token, error) {
	return lookupToken(f.ctx, f.tx, id)
}

// Withdraw makes the complete body unavailable while retaining its history and
// all references for ordinary expiry.
func (f *filing) Withdraw(id string) error {
	_, err := f.tx.ExecContext(f.ctx, `
UPDATE articles SET unavailable = 1 WHERE history_id = (
	SELECT id FROM history WHERE message_id = ?
)`, id)
	return err
}
