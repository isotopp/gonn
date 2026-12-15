package postlimit

// Accounts returns the number of accounts the counter remembers: those with
// a post in the last hour, and older ones the next sweep will drop.
func (c *Counter) Accounts() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.accounts)
}
