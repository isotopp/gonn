package listen_test

import (
	"errors"
	"net"
	"runtime"
	"syscall"
	"testing"

	"github.com/isotopp/gonn/internal/listen"
)

func open(t *testing.T, address string, leaving ...net.Listener) net.Listener {
	t.Helper()
	listener, err := listen.Listen(t.Context(), address, leaving...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return listener
}

// answers says whether a connection to address gets to one of the listeners.
func answers(t *testing.T, address string, listener net.Listener) {
	t.Helper()
	client, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if conn.RemoteAddr().String() != client.LocalAddr().String() {
		t.Errorf("%s has a connection from %s; want %s", listener.Addr(), conn.RemoteAddr(), client.LocalAddr())
	}
}

func TestTakingOverAPort(t *testing.T) {
	t.Parallel()
	old := open(t, "127.0.0.1:0")
	address := old.Addr().String()
	_, port, _ := net.SplitHostPort(address)
	// Not all addresses elsewhere, for which macOS may ask the user.
	wider := []string{net.JoinHostPort("localhost", port)}
	if runtime.GOOS == "linux" {
		wider = append(wider, net.JoinHostPort("0.0.0.0", port), net.JoinHostPort("::", port))
	}
	for _, next := range wider {
		// Without the word that the old one leaves, it is in the way.
		if _, err := listen.Listen(t.Context(), next); !errors.Is(err, syscall.EADDRINUSE) {
			t.Fatalf("%s beside %s: %v", next, address, err)
		}
		// Given up again, the old one goes on.
		if err := open(t, next, old).Close(); err != nil {
			t.Fatal(err)
		}
		answers(t, address, old)
		// Afterwards nobody else gets in, neither beside the old one nor beside the new.
		taken := open(t, next, old)
		if _, err := listen.Listen(t.Context(), address, open(t, "127.0.0.1:0")); !errors.Is(err, syscall.EADDRINUSE) {
			t.Errorf("%s: a third listener: %v", next, err)
		}
		_ = old.Close()
		answers(t, address, taken)
		old = open(t, address, taken)
		_ = taken.Close()
		answers(t, address, old)
	}
}

// The port of another program stays refused, and what leaves goes on.
func TestAPortOfSomebodyElse(t *testing.T) {
	t.Parallel()
	old, other := open(t, "127.0.0.1:0"), open(t, "127.0.0.1:0")
	if _, err := listen.Listen(t.Context(), other.Addr().String(), old); !errors.Is(err, syscall.EADDRINUSE) {
		t.Fatalf("the port of another: %v", err)
	}
	answers(t, old.Addr().String(), old)
	if runtime.GOOS != "linux" {
		return // Elsewhere 127.0.0.2 is not there.
	}
	_, port, _ := net.SplitHostPort(old.Addr().String())
	open(t, net.JoinHostPort("127.0.0.2", port))
	if _, err := listen.Listen(t.Context(), net.JoinHostPort("0.0.0.0", port), old); !errors.Is(err, syscall.EADDRINUSE) {
		t.Fatalf("all addresses, of which another has one: %v", err)
	}
	answers(t, old.Addr().String(), old)
}
