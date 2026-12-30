package management

import "net"

// WrapListener puts wrap around the listener that the change has opened.
func (c *Change) WrapListener(wrap func(net.Listener) net.Listener) {
	c.next.listener = wrap(c.next.listener)
}
