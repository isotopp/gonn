package main

import (
	"errors"
	"net"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

// When a connection cannot be taken, the daemon tries again, says so once a minute,
// and ends only with its context.
func TestAcceptGoesOnAfterAnError(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		taken := new(net.UnixConn)
		begin := time.Now()
		tries, warnings := 0, 0
		accept := func() (*net.UnixConn, error) {
			if tries++; time.Since(begin) < 150*time.Second {
				return nil, &net.OpError{Op: "accept", Err: syscall.EMFILE}
			}
			return taken, nil
		}
		conn, err := newPatientAccept(accept, func(err error) {
			if !errors.Is(err, syscall.EMFILE) {
				t.Errorf("warned of %v", err)
			}
			warnings++
		}).next(t.Context())
		if conn != taken || err != nil {
			t.Fatalf("got %v, %v; want the connection", conn, err)
		}
		if warnings != 3 {
			t.Errorf("%d warnings in 150 s; want one a minute, the first at once", warnings)
		}
		if tries > 2000 {
			t.Errorf("%d tries in 150 s", tries)
		}
	})
}

// A socket that is closed takes no more connections, whoever closed it.
func TestAcceptEndsWhenTheSocketIsClosed(t *testing.T) {
	t.Parallel()
	accept := newPatientAccept(func() (*net.UnixConn, error) {
		return nil, &net.OpError{Op: "accept", Err: net.ErrClosed}
	}, func(err error) { t.Errorf("warned of %v", err) })
	if _, err := accept.next(t.Context()); !errors.Is(err, net.ErrClosed) {
		t.Errorf("got %v", err)
	}
}
