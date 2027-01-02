package weblogin_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/weblogin"
)

// While one network has hundreds of logins waiting, those from elsewhere get their
// password check soon. A client that sends several requests at once, each with its
// login, gets an answer to each.
func TestAFullLineHoldsUpNobodyElse(t *testing.T) {
	t.Parallel()
	const hash = 50 * time.Millisecond
	for name, crowd := range map[string]struct {
		logins int
		// login is the i-th of the crowd.
		login func(i int) (address, forwarded, name string, right bool)
	}{
		"one account": {600, func(int) (string, string, string, bool) {
			return "192.0.2.1", "", "mallory", true
		}},
		"many accounts of one address": {600, func(i int) (string, string, string, bool) {
			return "192.0.2.1", "", fmt.Sprintf("reader%d", i), true
		}},
		"an IPv6 /48": {3000, func(i int) (string, string, string, bool) {
			return fmt.Sprintf("2001:db8:1:%x::1", i/15), "", fmt.Sprintf("guess%d", i), false
		}},
		"behind the trusted proxy": {600, func(i int) (string, string, string, bool) {
			return "127.0.0.1", "192.0.2.1", fmt.Sprintf("reader%d", i), true
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				gate := weblogin.New(loginguard.New(loginguard.DefaultOptions(), nil, nil), nil)
				gate.SetWait(20 * time.Second)
				gate.SetTrustedProxies([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")})
				login := func(address, forwarded, name string, right bool) (status int, took time.Duration) {
					r := httptest.NewRequest(http.MethodPost, "/", nil)
					r.RemoteAddr = netip.AddrPortFrom(netip.MustParseAddr(address), 1).String()
					if forwarded != "" {
						r.Header.Set("X-Forwarded-For", forwarded)
					}
					began := time.Now()
					refusal := gate.CheckReader(httptest.NewRecorder(), r, "test", name, func() bool {
						time.Sleep(hash)
						return right
					})
					if refusal != nil {
						return refusal.Status, time.Since(began)
					}
					return http.StatusOK, time.Since(began)
				}
				var logins sync.WaitGroup
				for i := range crowd.logins {
					logins.Go(func() { login(crowd.login(i)) })
				}
				time.Sleep(hash / 2)
				for i := range 5 {
					// A wait of at most two checks, and the login's own.
					if status, took := login("127.0.0.1", fmt.Sprintf("198.51.100.%d", i+1), "ann", true); status != http.StatusOK || took >= 3*hash {
						t.Errorf("login %d from elsewhere got %d after %s; want 200 in less than %s", i+1, status, took, 3*hash)
					}
				}
				var app sync.WaitGroup
				for range 6 {
					app.Go(func() {
						if status, took := login("198.51.100.9", "", "peer", true); status != http.StatusOK || took > 8*hash {
							t.Errorf("one of 6 requests at once got %d after %s", status, took)
						}
					})
				}
				app.Wait()
				logins.Wait()
			})
		})
	}
}
