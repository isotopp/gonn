package main

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// stoppingContext ends when it is used for the given time, so that a stop
// meets the start at one step after the other.
type stoppingContext struct {
	context.Context
	stop context.CancelFunc
	left atomic.Int64
	once sync.Once
}

func (c *stoppingContext) use() {
	if c.left.Add(-1) <= 0 {
		c.once.Do(c.stop)
	}
}

func (c *stoppingContext) Done() <-chan struct{} { c.use(); return c.Context.Done() }
func (c *stoppingContext) Err() error            { c.use(); return c.Context.Err() }

// systemd counts an error code as a failure of the unit, also while it stops it.
func TestAStopDuringTheStartIsNoFailure(t *testing.T) {
	binary := buildControlTestBinary(t)
	newSite := func() string {
		site := filepath.Join(t.TempDir(), "site")
		initControlTestSite(t, binary, site)
		return site
	}
	site := newSite()
	for uses := int64(0); uses <= 100; uses += 2 {
		under, stop := context.WithCancel(t.Context())
		ctx := &stoppingContext{Context: under, stop: stop}
		ctx.left.Store(uses)
		err := serveSite(ctx, site, nil, io.Discard)
		stop()
		if err != nil && (strings.Contains(err.Error(), "lock held by current process") || strings.Contains(err.Error(), "database is locked")) {
			// The stop before this one came while a store was being opened or
			// written. It can then stay locked until the process ends, which only
			// this test survives.
			site = newSite()
			uses -= 2
			continue
		}
		if err != nil {
			t.Errorf("stopped at use %d of the context: %v", uses, err)
		}
	}
}
