// Package gate keeps an operation out while others are under way, without
// making anybody wait for longer than it makes sense to.
package gate

import (
	"context"
	"sync"
	"time"
)

// askEvery is how often Shut asks whether it waits in vain.
const askEvery = 50 * time.Millisecond

// Gate lets any number of users in at once, until one caller shuts it. From
// then on nobody else gets in, so those inside leave and the caller is alone,
// however many more would come. Unlike the Lock of a sync.RWMutex, Shut can
// give up, and so can Enter. The zero Gate is open.
type Gate struct {
	mu     sync.Mutex
	inside int
	// opened is closed when the gate opens again, and nil while it is open.
	opened chan struct{}
	// empty is closed when the last user leaves the shut gate.
	empty chan struct{}
}

// TryEnter enters the gate if it is open. The caller calls leave once.
// Otherwise leave is nil, and opened is closed when it is worth another try.
func (g *Gate) TryEnter() (leave func(), opened <-chan struct{}) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.opened != nil {
		return nil, g.opened
	}
	g.inside++
	return g.leave, nil
}

// Enter waits until the gate is open and enters it, or returns the error of
// ctx. The caller calls leave once.
func (g *Gate) Enter(ctx context.Context) (leave func(), err error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		leave, opened := g.TryEnter()
		if leave != nil {
			return leave, nil
		}
		select {
		case <-opened:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (g *Gate) leave() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.inside--; g.inside == 0 && g.empty != nil {
		close(g.empty)
		g.empty = nil
	}
}

// TryShut shuts the gate if nobody is inside and nobody has shut it. The
// caller calls open once.
func (g *Gate) TryShut() (open func(), ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.opened != nil || g.inside > 0 {
		return nil, false
	}
	g.opened = make(chan struct{})
	return g.open, true
}

// Shut keeps new users out, and returns when those inside have left. The caller
// calls open once. If another caller has shut the gate, it waits for that one
// first.
//
// While it waits, it asks stuck now and then why those inside may never leave.
// On an error it gives up, opens the gate again and returns the error. It does
// the same when ctx ends.
func (g *Gate) Shut(ctx context.Context, stuck func() error) (open func(), err error) {
	ask := time.NewTicker(askEvery)
	defer ask.Stop()
	wait := func(done <-chan struct{}) error {
		for {
			select {
			case <-done:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			case <-ask.C:
				if err := stuck(); err != nil {
					return err
				}
			}
		}
	}
	var empty <-chan struct{}
	for {
		g.mu.Lock()
		other := g.opened
		if other == nil {
			g.opened = make(chan struct{})
			if g.inside > 0 {
				g.empty = make(chan struct{})
				empty = g.empty
			}
		}
		g.mu.Unlock()
		if other == nil {
			break
		}
		if err := wait(other); err != nil {
			return nil, err
		}
	}
	if empty != nil {
		if err := wait(empty); err != nil {
			g.open()
			return nil, err
		}
	}
	return g.open, nil
}

func (g *Gate) open() {
	g.mu.Lock()
	defer g.mu.Unlock()
	close(g.opened)
	g.opened, g.empty = nil, nil
}
