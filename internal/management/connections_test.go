package management_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/site"
)

// elsewhere lets connections seem to come from another address than loopback.
type elsewhere struct {
	net.Listener
	from atomic.Pointer[net.TCPAddr]
}

type visitor struct {
	net.Conn
	from *net.TCPAddr
}

func (l *elsewhere) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return visitor{conn, l.from.Load()}, nil
}

func (v visitor) RemoteAddr() net.Addr { return v.from }

// The HTTPS listener has the limit for an address from the settings, and a reload
// changes it and who is exempt.
func TestWebConnectionsOfAnAddressAreLimited(t *testing.T) {
	t.Parallel()
	h := newHarness(t, func(o *management.Options) { o.MaxConnections = 100 })
	place := new(elsewhere)
	settings := site.WebSettings{Enabled: true, Address: "localhost:0", Peers: true}
	reload := func(limit int, proxies string) {
		t.Helper()
		settings.MaxConnectionsPerAddress, settings.TrustedProxies = limit, proxies
		change, err := h.service.PrepareHTTPS(settings)
		if err != nil {
			t.Fatal(err)
		}
		if place.Listener == nil {
			change.WrapListener(func(l net.Listener) net.Listener { place.Listener = l; return place })
		}
		change.Commit()
	}
	reload(2, "")
	base := "https://" + h.service.Address()

	// visit gets a page over a new connection and leaves it open.
	visit := func(from string) error {
		place.from.Store(&net.TCPAddr{IP: net.ParseIP(from), Port: 4000})
		transport := h.client.Transport.(*http.Transport).Clone()
		transport.DisableKeepAlives = false
		t.Cleanup(transport.CloseIdleConnections)
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/style.css", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := transport.RoundTrip(r)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		_, err = io.Copy(io.Discard, resp.Body)
		return err
	}
	expect := func(when, from string, admitted ...bool) {
		t.Helper()
		for i, want := range admitted {
			if err := visit(from); (err == nil) != want {
				t.Errorf("%s: connection %d from %s: %v; want it admitted: %v", when, i+1, from, err, want)
			}
		}
	}
	const crowd = "192.0.2.1"
	expect("limit 2", crowd, true, true, false)
	expect("limit 2", "192.0.2.2", true)
	reload(3, "")
	expect("limit 3", crowd, true, false)
	reload(3, crowd)
	expect("a trusted proxy", crowd, true, true)
	reload(3, "")
	expect("no longer trusted", crowd, false)
}

// The metrics listener has its own limit, so a full HTTPS listener does not keep the
// metrics from being read.
func TestMetricsConnectionsAreLimitedOnTheirOwn(t *testing.T) {
	t.Parallel()
	h := newHarness(t, func(o *management.Options) { o.MaxConnections = 1 })
	change, err := h.service.PrepareMetrics(site.MetricsSettings{Enabled: true, Address: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	change.Commit()
	visit := func(url string) error {
		transport := h.client.Transport.(*http.Transport).Clone()
		transport.DisableKeepAlives = false
		t.Cleanup(transport.CloseIdleConnections)
		resp, err := (&http.Client{Transport: transport, Timeout: time.Minute}).Get(url)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		_, err = io.Copy(io.Discard, resp.Body)
		return err
	}
	if err := visit(h.base + "/style.css"); err != nil {
		t.Fatal(err)
	}
	if err := visit(h.base + "/style.css"); err == nil {
		t.Error("a second connection to the full HTTPS listener was admitted")
	}
	// An answer is enough, and the harness has no store to give metrics of.
	metrics := "http://" + h.service.MetricsAddress() + "/"
	const limit = 32
	for i := range limit {
		if err := visit(metrics); err != nil {
			t.Fatalf("connection %d to the metrics listener: %v", i+1, err)
		}
	}
	if err := visit(metrics); err == nil {
		t.Errorf("connection %d to the metrics listener was admitted", limit+1)
	}
}
