package loginguard_test

import (
	"fmt"
	"net/netip"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"gonn/internal/loginguard"
)

// attempt is a login as the services do it: it waits in line, then for the
// delay, checks the password, and leaves. It reports whether the password was
// checked.
func attempt(c *loginguard.Counter, a netip.Addr, name string, right bool) bool {
	place := c.Join(a, name)
	defer place.Leave()
	<-place.Ready()
	delay, locked := c.Check(a, name)
	if locked {
		return false
	}
	time.Sleep(delay)
	time.Sleep(hashTime)
	if right {
		c.Succeed(a, name)
	} else {
		c.Fail(a, name)
	}
	return true
}

const hashTime = 50 * time.Millisecond

// Many guesses at one name from one address, all sent at once, come at the
// speed of its delay and not side by side. Logins of the guesser's own do not
// help, nor do those of the owner elsewhere, who does not wait for the guesses.
func TestGuessesAtOneNameFromOneAddressWaitInLine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := loginguard.New(loginguard.DefaultOptions(), nil, nil)
		guesser, elsewhere := addr("192.0.2.1"), addr("192.0.2.2")
		var guesses sync.WaitGroup
		var mu sync.Mutex
		checked := 0
		for range 100 {
			guesses.Go(func() {
				if attempt(c, guesser, "alice", false) {
					mu.Lock()
					checked++
					mu.Unlock()
				}
			})
		}
		for range 120 {
			time.Sleep(time.Second)
			attempt(c, guesser, "mallory", true)
		}
		mu.Lock()
		got := checked
		mu.Unlock()
		// 5 at once, then after 1, 2, 4, 8, 16, 30 and 30 seconds.
		if got < 5 || got > 14 {
			t.Errorf("%d guesses in two minutes; want about 12", got)
		}
		began := time.Now()
		if !attempt(c, elsewhere, "alice", true) || time.Since(began) > 31*time.Second {
			t.Errorf("the owner got in after %s", time.Since(began))
		}
		guesses.Wait()
	})
}

// A client that sends several requests at once, each with the right password,
// loses nothing by the line. This holds also while others guess at its name
// elsewhere: the logins wait side by side then.
func TestGoodLoginsAtOnceDoNotWaitForEachOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := loginguard.New(loginguard.DefaultOptions(), nil, nil)
		all := func(within time.Duration) {
			t.Helper()
			began := time.Now()
			var logins sync.WaitGroup
			for range 8 {
				logins.Go(func() { attempt(c, addr("192.0.2.1"), "peer", true) })
			}
			logins.Wait()
			if took := time.Since(began); took > within {
				t.Errorf("8 logins took %s; want at most %s", took, within)
			}
		}
		all(2 * hashTime)
		for i := range 30 {
			c.Fail(addr(fmt.Sprintf("198.51.100.%d", i+1)), "peer")
		}
		all(30*time.Second + 2*hashTime)
	})
}

// Who leaves before their turn does not hold up those behind them.
func TestLeavingTheLine(t *testing.T) {
	c := loginguard.New(loginguard.Options{DelayAfter: 1}, nil, nil)
	a := addr("192.0.2.1")
	ready := func(p *loginguard.Place) bool {
		select {
		case <-p.Ready():
			return true
		default:
			return false
		}
	}
	first, second, third := c.Join(a, "alice"), c.Join(a, "alice"), c.Join(a, "alice")
	if !ready(first) || ready(second) || ready(third) {
		t.Fatal("want only the first to be ready")
	}
	if other, elsewhere := c.Join(a, "bob"), c.Join(addr("192.0.2.2"), "alice"); !ready(other) || !ready(elsewhere) {
		t.Fatal("another name or address waits for this one")
	}
	second.Leave()
	first.Leave()
	first.Leave() // Again, which does nothing.
	if !ready(third) {
		t.Fatal("the third is not ready after the others left")
	}
	fourth := c.Join(a, "alice")
	if ready(fourth) {
		t.Fatal("the fourth is ready beside the third")
	}
	third.Leave()
	if !ready(fourth) {
		t.Fatal("the fourth is not ready")
	}
}
