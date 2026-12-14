package tests

import (
	"strings"
	"testing"

	"gonn/internal/site"
)

// The plain metrics listener serves peer names and traffic without
// authentication, so gonn warns once at start and once on each reload
// while it listens on anything but loopback (S6 of the security review,
// US-06). The check is made on the address the listener is bound to, so
// a host name counts as what it resolves to.
func TestExposedMetricsListenerIsWarnedAbout(t *testing.T) {
	t.Parallel()
	const warning = "WARN plain metrics listener is not on loopback"
	for _, address := range []struct {
		bind    string
		exposed bool
	}{
		{"127.0.0.1:0", false},
		{"[::1]:0", false},
		{"localhost:0", false},
		{"0.0.0.0:0", true},
		{":0", true},
	} {
		t.Run(address.bind, func(t *testing.T) {
			binary := buildControlTestBinary(t)
			siteDir := shortControlTestDir(t)
			initControlTestSite(t, binary, siteDir)
			editSiteConfig(t, siteDir, func(cfg *site.Config) {
				cfg.Metrics.Enabled = true
				cfg.Metrics.Address = address.bind
			})
			s := &syncRoundSite{t: t, binary: binary, site: siteDir}
			s.start()
			t.Cleanup(s.stop)

			want := 0
			if address.exposed {
				want = 1
			}
			expectLogged(t, s, warning, want)
			s.control("reload")
			if address.exposed {
				want = 2
			}
			expectLogged(t, s, warning, want)
			if address.exposed {
				line := matchingLines(s.log, warning)[0]
				listener := transitTestAddress(t, s.control("stats"), "metrics HTTP")
				if !strings.Contains(line, "address="+listener) {
					t.Errorf("warning %q does not name the listener %s", line, listener)
				}
			}
		})
	}
}
