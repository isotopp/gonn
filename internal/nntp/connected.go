package nntp

import "sync"

// connected knows who is logged in, by name, with the number of sessions of each. A
// legacy peer that feeds counts as logged in. Its lock is a leaf.
type connected struct {
	mu      sync.Mutex
	peers   map[string]int
	readers map[string]int // By the ID of the account.
}

func newConnected() *connected {
	return &connected{peers: map[string]int{}, readers: map[string]int{}}
}

// enter counts a session of name, in peers or readers. It returns the function that
// stops counting it, which may be called more than once.
func (c *connected) enter(who map[string]int, name string) (leave func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	who[name]++
	return sync.OnceFunc(func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if who[name]--; who[name] == 0 {
			delete(who, name)
		}
	})
}

// Connected counts the peers and the reader accounts that have a session now, each
// once, however many sessions it has.
func (s *Service) Connected() (peers, readers int) {
	s.connected.mu.Lock()
	defer s.connected.mu.Unlock()
	return len(s.connected.peers), len(s.connected.readers)
}
