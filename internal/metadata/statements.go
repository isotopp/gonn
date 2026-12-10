package metadata

import (
	"context"
	"database/sql"
	"sync"
)

// statementCache holds statements prepared on the pool, which database/sql
// keeps prepared on each connection that has run them. The SQLite driver
// otherwise parses the SQL text on every call, which costs more than
// executing the small statements of a filing.
type statementCache struct {
	db    *sql.DB
	mu    sync.Mutex
	stmts map[string]*sql.Stmt
}

func (c *statementCache) get(query string) (*sql.Stmt, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if stmt := c.stmts[query]; stmt != nil {
		return stmt, nil
	}
	// Preparing is not interrupted by a caller's cancellation.
	stmt, err := c.db.PrepareContext(context.Background(), query)
	if err != nil {
		return nil, err
	}
	if c.stmts == nil {
		c.stmts = make(map[string]*sql.Stmt)
	}
	c.stmts[query] = stmt
	return stmt, nil
}

func (c *statementCache) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, stmt := range c.stmts {
		_ = stmt.Close()
	}
	c.stmts = nil
}

// writeTx runs a filing transaction's statements through the cache.
type writeTx struct {
	tx    *sql.Tx
	cache *statementCache
}

func (w writeTx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	stmt, err := w.cache.get(query)
	if err != nil {
		return nil, err
	}
	return w.tx.StmtContext(ctx, stmt).ExecContext(ctx, args...)
}

func (w writeTx) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	stmt, err := w.cache.get(query)
	if err != nil {
		// Running the query unprepared reports the same error through the Row.
		return w.tx.QueryRowContext(ctx, query, args...)
	}
	return w.tx.StmtContext(ctx, stmt).QueryRowContext(ctx, args...)
}

// QueryRowContext runs a query outside any transaction through the cache.
func (c *statementCache) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	stmt, err := c.get(query)
	if err != nil {
		return c.db.QueryRowContext(ctx, query, args...)
	}
	return stmt.QueryRowContext(ctx, args...)
}
