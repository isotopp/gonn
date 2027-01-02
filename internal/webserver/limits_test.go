package webserver_test

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/webserver"
)

// place is a listener that clients call from the addresses they like.
type place struct {
	calls  chan net.Conn
	fails  chan error
	closed chan struct{}
}

func (p *place) Accept() (net.Conn, error) {
	select {
	case conn := <-p.calls:
		return conn, nil
	case err := <-p.fails:
		return nil, err
	case <-p.closed:
		return nil, net.ErrClosed
	}
}

func (p *place) Close() error   { close(p.closed); return nil }
func (p *place) Addr() net.Addr { return &net.TCPAddr{} }

type caller struct {
	net.Conn
	from net.Addr
}

func (c caller) RemoteAddr() net.Addr { return c.from }

// served runs a server behind limits in the time of a synctest bubble.
func served(t *testing.T, limits *webserver.Limits) *place {
	p := &place{calls: make(chan net.Conn), fails: make(chan error), closed: make(chan struct{})}
	server := webserver.New(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "a page") }))
	ended := make(chan error, 1)
	go func() { ended <- server.Serve(limits.Listener(p)) }()
	t.Cleanup(func() {
		_ = server.Close()
		if err := <-ended; !errors.Is(err, http.ErrServerClosed) {
			t.Errorf("the server ended with %v", err)
		}
	})
	return p
}

// visit connects from an address, and returns the open connection if it gets a page,
// or nil if it is closed without a word.
func (p *place) visit(t *testing.T, from string) net.Conn {
	t.Helper()
	near, far := net.Pipe()
	t.Cleanup(func() { _ = near.Close() })
	p.calls <- caller{far, net.TCPAddrFromAddrPort(netip.AddrPortFrom(netip.MustParseAddr(from), 4000))}
	_ = near.SetDeadline(time.Now().Add(time.Second))
	answer := make([]byte, 1000)
	_, err := io.WriteString(near, "GET / HTTP/1.1\r\nHost: news.example.net\r\n\r\n")
	if err == nil {
		var n int
		n, err = near.Read(answer)
		answer = answer[:n]
	}
	switch {
	case err == nil && bytes.HasSuffix(answer, []byte("a page")):
		return near
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrClosedPipe):
		return nil
	}
	t.Fatalf("%s got %q, %v", from, answer, err)
	return nil
}

// each connects from the addresses one after the other. Those marked with ! are to be
// refused.
func (p *place) each(t *testing.T, visitors ...string) (open []net.Conn) {
	t.Helper()
	for i, visitor := range visitors {
		from, refused := strings.CutPrefix(visitor, "!")
		conn := p.visit(t, from)
		if (conn == nil) != refused {
			t.Errorf("connection %d, from %s: refused %v; want %v", i+1, from, conn == nil, refused)
		}
		open = append(open, conn)
	}
	return open
}

func TestConnectionsAreLimitedInAll(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		limits := webserver.NewLimits("test", 3)
		p := served(t, limits)
		// Nobody is exempt from this limit.
		open := p.each(t, "127.0.0.1", "127.0.0.1", "192.0.2.1", "!192.0.2.2", "!127.0.0.1")
		_ = open[0].Close()
		synctest.Wait()
		p.each(t, "192.0.2.2", "!192.0.2.3")
		// An idle connection is closed after a while, and gives its place back.
		time.Sleep(2 * time.Minute)
		p.each(t, "192.0.2.4", "192.0.2.5")
	})
}

func TestConnectionsAreLimitedForEachAddress(t *testing.T) {
	t.Parallel()
	proxies := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("2001:db8:ffff::/48")}
	for _, c := range []struct {
		name            string
		total, per      int
		visitors, later []string
	}{
		{"IPv4", 100, 2, []string{"192.0.2.1", "192.0.2.1", "!192.0.2.1", "!::ffff:192.0.2.1", "192.0.2.2"}, []string{"192.0.2.1", "!192.0.2.1"}},
		{"IPv6 by its /64", 100, 2, []string{"2001:db8::1", "2001:db8::2", "!2001:db8::3", "2001:db8:0:1::1"}, []string{"2001:db8::3", "!2001:db8::1"}},
		{"loopback", 100, 1, []string{"127.0.0.1", "127.0.0.1", "127.0.0.2", "::1", "::1", "::ffff:127.0.0.1"}, nil},
		{"trusted proxies", 100, 1, []string{"10.0.0.1", "10.0.0.1", "::ffff:10.0.0.1", "2001:db8:ffff::1", "2001:db8:ffff::1"}, nil},
		{"never more than half of all", 4, 100, []string{"192.0.2.1", "192.0.2.1", "!192.0.2.1", "192.0.2.2", "192.0.2.2", "!192.0.2.3"}, []string{"192.0.2.3", "!192.0.2.3"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				limits := webserver.NewLimits("test", c.total)
				limits.SetPerAddress(c.per, proxies)
				p := served(t, limits)
				_ = p.each(t, c.visitors...)[0].Close()
				synctest.Wait()
				p.each(t, c.later...)
			})
		})
	}
}

// A new limit is for new connections, and knows those that are open.
func TestTheLimitForAnAddressChanges(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		limits := webserver.NewLimits("test", 100)
		limits.SetPerAddress(1, []netip.Prefix{netip.MustParsePrefix("192.0.2.1/32")})
		p := served(t, limits)
		p.each(t, "192.0.2.1", "192.0.2.1", "192.0.2.2", "!192.0.2.2")
		limits.SetPerAddress(3, nil)
		p.each(t, "192.0.2.1", "!192.0.2.1", "192.0.2.2", "192.0.2.2", "!192.0.2.2")
	})
}

type lockedLog struct {
	mu   sync.Mutex
	data bytes.Buffer
}

func (l *lockedLog) Write(data []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.data.Write(data)
}

// take returns what was logged since the last call.
func (l *lockedLog) take() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	defer l.data.Reset()
	return l.data.String()
}

// Refusals are logged at once, and then once a minute with their number. It changes
// the default logger, so it is not parallel.
func TestRefusalsAreLoggedOnceAMinute(t *testing.T) {
	var log lockedLog
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}})))
	defer slog.SetDefault(before)
	synctest.Test(t, func(t *testing.T) {
		limits := webserver.NewLimits("test", 4)
		limits.SetPerAddress(1, nil)
		p := served(t, limits)
		p.each(t, "192.0.2.1", "!192.0.2.1", "!192.0.2.1", "127.0.0.1", "127.0.0.1", "127.0.0.1", "!192.0.2.9")
		expect := func(when string, want ...string) {
			t.Helper()
			synctest.Wait()
			if got := log.take(); got != strings.Join(want, "") {
				t.Errorf("%s:\n%swant\n%s", when, got, strings.Join(want, ""))
			}
		}
		line := func(count, total, address, addr string) string {
			return `level=WARN msg="web connections refused" service=test count=` + count + " over-total=" + total + " over-address=" + address + " addr=" + addr + "\n"
		}
		expect("at once", line("1", "0", "1", "192.0.2.1"))
		time.Sleep(time.Minute)
		expect("after a minute", line("2", "1", "1", "192.0.2.9"))
		time.Sleep(10 * time.Minute)
		expect("without more refusals")
		p.each(t, "192.0.2.1", "!192.0.2.1")
		expect("the next one", line("1", "0", "1", "192.0.2.1"))
	})
}

// Too many open files end by themselves, so the server goes on. The log has the first
// failure and the end, and the numbers have all.
func TestAcceptsThatFail(t *testing.T) {
	var log lockedLog
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(before)
	synctest.Test(t, func(t *testing.T) {
		limits := webserver.NewLimits("test", 2)
		limits.SetPerAddress(1, nil)
		p := served(t, limits)
		full := &net.OpError{Op: "accept", Net: "tcp", Err: os.NewSyscallError("accept", syscall.EMFILE)}
		p.fails <- full
		p.fails <- full
		p.each(t, "192.0.2.1", "!192.0.2.1", "192.0.2.2", "!192.0.2.3", "!192.0.2.4")
		synctest.Wait()
		got := log.take()
		for text, want := range map[string]int{
			`level=WARN msg="cannot accept connections" service=test address=:0 error="accept tcp: accept: too many open files"`: 1,
			`level=INFO msg="connections are accepted again" service=test address=:0`:                                            1,
			"Accept error": 0,
		} {
			if n := strings.Count(got, text); n != want {
				t.Errorf("%d times %q; want %d in\n%s", n, text, want, got)
			}
		}
		want := webserver.Stats{Service: "test", Open: 2, Total: 2, OverTotal: 2, OverAddress: 1, AcceptFailed: 2}
		if got := limits.Stats(); got != want {
			t.Errorf("the numbers are %+v; want %+v", got, want)
		}
	})
}

func TestMaxConnections(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		files    uint64
		sessions int
		want     int
	}{
		{256, 256, 16},
		{1024, 256, 256},
		{65536, 256, 16384},
		{1024, 600, 168},  // What NNTP and the stores leave.
		{2048, 4000, 128}, // They want all: some connections stay for the web.
		{8, 256, 1},
		{1 << 63, 256, 16384}, // No limit.
	} {
		if got := webserver.MaxConnections(c.files, c.sessions); got != c.want {
			t.Errorf("%d files and %d sessions: %d connections; want %d", c.files, c.sessions, got, c.want)
		}
	}
}
