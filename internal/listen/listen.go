// Package listen opens a listener that takes over the port of others of this process,
// without a moment in which nobody listens.
package listen

import (
	"context"
	"errors"
	"net"
	"syscall"

	"golang.org/x/sys/unix"
)

// Listen listens on a TCP address. leaving are listeners of this process that the
// caller closes if it takes the new one. They serve until then, and go on if it does
// not, or if Listen fails.
//
// Linux refuses 0.0.0.0:8443 while 127.0.0.1:8443 has a listener, also one of the same
// process. Closing the old one first could leave neither: the new address may be
// refused for another reason, or a later step of the change may fail. So the listeners
// that leave get SO_REUSEPORT for the moment in which the new one is opened with it.
// The system allows such an overlap only among sockets of one user that all have it, so
// the port of another program is refused as before.
func Listen(ctx context.Context, address string, leaving ...net.Listener) (net.Listener, error) {
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", address)
	if !errors.Is(err, syscall.EADDRINUSE) {
		return listener, err
	}
	_, port, _ := net.SplitHostPort(address)
	var shared []net.Listener
	defer func() {
		for _, one := range shared {
			_ = sharePort(one, false)
		}
	}()
	for _, one := range leaving {
		if _, has, _ := net.SplitHostPort(one.Addr().String()); has == port && sharePort(one, true) == nil {
			shared = append(shared, one)
		}
	}
	if len(shared) == 0 {
		return nil, err
	}
	config := net.ListenConfig{Control: func(_, _ string, conn syscall.RawConn) error { return setReusePort(conn, true) }}
	if listener, err = config.Listen(ctx, "tcp", address); err != nil {
		return nil, err
	}
	shared = append(shared, listener)
	return listener, nil
}

func sharePort(listener net.Listener, on bool) error {
	socket, ok := listener.(syscall.Conn)
	if !ok {
		return errors.ErrUnsupported
	}
	conn, err := socket.SyscallConn()
	if err != nil {
		return err
	}
	return setReusePort(conn, on)
}

func setReusePort(conn syscall.RawConn, on bool) error {
	value := 0
	if on {
		value = 1
	}
	var failed error
	if err := conn.Control(func(fd uintptr) {
		failed = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEPORT, value)
	}); err != nil {
		return err
	}
	return failed
}
