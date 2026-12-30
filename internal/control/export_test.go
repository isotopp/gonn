package control

import (
	"net"
	"testing"
)

// PretendUsers makes the commands of a test think that user caller runs them, and
// that user listener listens on the socket. A negative number changes nothing.
func PretendUsers(t *testing.T, callerID, listenerID int) {
	oldCaller, oldPeer := caller, peerUser
	t.Cleanup(func() { caller, peerUser = oldCaller, oldPeer })
	if callerID >= 0 {
		caller = func() int { return callerID }
	}
	if listenerID >= 0 {
		peerUser = func(*net.UnixConn) (int, error) { return listenerID, nil }
	}
}
