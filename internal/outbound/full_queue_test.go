package outbound_test

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"

	"gonn/internal/outbound"
	"gonn/internal/peers"
)

// queueDisk makes every change of a queue fail as on a full disk while full is
// set.
type queueDisk struct {
	full   atomic.Bool
	failed atomic.Int64
}

// sqliteFull is the error of SQLite on a full disk.
type sqliteFull struct{}

func (sqliteFull) Error() string { return "database or disk is full (13)" }
func (sqliteFull) Code() int     { return 13 }

func (d *queueDisk) fault() error {
	if !d.full.Load() {
		return nil
	}
	d.failed.Add(1)
	return sqliteFull{}
}

func (d *queueDisk) wrap(base driver.Connector) driver.Connector { return &diskConnector{base, d} }

type diskConnector struct {
	driver.Connector
	disk *queueDisk
}

func (c *diskConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &diskConn{conn, c.disk}, nil
}

type diskConn struct {
	driver.Conn
	disk *queueDisk
}

func (c *diskConn) Unwrap() driver.Conn { return c.Conn }

func (c *diskConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if err := c.disk.fault(); err != nil {
		return nil, err
	}
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
}

func (c *diskConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}

func (c *diskConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	return c.Conn.(driver.ConnPrepareContext).PrepareContext(ctx, query)
}

func (c *diskConn) BeginTx(ctx context.Context, options driver.TxOptions) (driver.Tx, error) {
	if err := c.disk.fault(); err != nil {
		return nil, err
	}
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, options)
}

// When a peer's queue cannot be written, delivery goes on: every article is
// offered once, the oldest too, and all leave the queue once there is space.
func TestDeliveryWithAFullQueue(t *testing.T) {
	for _, connections := range []peers.Connections{1, 4} {
		t.Run(fmt.Sprint(connections), func(t *testing.T) {
			bothModes(t, func(t *testing.T, streams bool) {
				disk := new(queueDisk)
				h := newHarness(t, harnessOptions{disk: disk, connections: connections, window: 64})
				ids := h.addMany(1500) // More than one read of the queue.
				disk.full.Store(true)
				m := newMarket(streams)
				m.serve(h, 100)
				m.release()
				h.start()
				for range 20 {
					h.retry()
				}
				m.wait(t, "every article", func() bool { return len(m.taken) == len(ids) })
				h.retry()
				h.settle()
				if disk.failed.Load() == 0 {
					t.Error("no write failed")
				}
				if n := len(h.queuedIDs()); n == 0 {
					t.Error("the queue was written")
				}
				disk.full.Store(false)
				h.waitQueue()
				m.mu.Lock()
				defer m.mu.Unlock()
				for _, id := range ids {
					if len(m.offers[id]) != 1 {
						t.Fatalf("%s was offered %d times", id, len(m.offers[id]))
					}
				}
				if !slices.Equal(m.doubled, nil) {
					t.Errorf("offered twice at once: %v", m.doubled)
				}
			})
		})
	}
}

// What the peer defers is offered again after the usual delay, and not at once.
func TestDeferredArticlesWithAFullQueue(t *testing.T) {
	t.Parallel()
	disk := new(queueDisk)
	h := newHarness(t, harnessOptions{disk: disk})
	h.add("<later@example.net>")
	disk.full.Store(true)
	h.peer.play(func(w *wire) error {
		if err := streamingCapabilities(w); err != nil {
			return err
		}
		for _, code := range []string{"431", "438"} {
			if err := w.expect("CHECK <later@example.net>"); err != nil {
				return err
			}
			if err := w.send(code + " <later@example.net>"); err != nil {
				return err
			}
			if code == "431" {
				if err := w.quiet(50 * 1e6); err != nil {
					return err
				}
				h.offset.Add(int64(retryAdvance))
			}
		}
		return nil
	})
	h.start()
	h.peer.wait(t, "the second offer")
	h.settle()
	h.wantCounts(0, 1, 1)
	disk.full.Store(false)
	h.waitQueue()
}

// Delivery does not remember articles without limit.
func TestTooManyUnwrittenArticles(t *testing.T) {
	t.Parallel()
	disk := new(queueDisk)
	h := newHarness(t, harnessOptions{disk: disk})
	disk.full.Store(true)
	if err := outbound.WriteSettled(t.Context(), h.queue, outbound.MaxUnwritten-1, sqliteFull{}); err != nil {
		t.Errorf("below the limit: %v", err)
	}
	if err := outbound.WriteSettled(t.Context(), h.queue, outbound.MaxUnwritten, sqliteFull{}); !errors.Is(err, sqliteFull{}) {
		t.Errorf("at the limit: %v", err)
	}
	if err := outbound.WriteSettled(t.Context(), h.queue, 1, context.Canceled); !errors.Is(err, context.Canceled) {
		t.Errorf("after another error: %v", err)
	}
}
