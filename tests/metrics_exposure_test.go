package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/site"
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

// A token that somebody made up can be guessed, so gonn warns of a short one, but takes
// it: sites with one go on working.
func TestAShortMetricsTokenIsWarnedAbout(t *testing.T) {
	t.Parallel()
	const warning = "WARN metrics token has fewer than 32 characters"
	binary := buildControlTestBinary(t)
	siteDir := shortControlTestDir(t)
	initControlTestSite(t, binary, siteDir)
	token := filepath.Join(siteDir, "metrics.token")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(token, []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	short := strings.Repeat("s", 31)
	write(short)
	editSiteConfig(t, siteDir, func(cfg *site.Config) {
		cfg.Web.Enabled = true
		cfg.Web.Address = "127.0.0.1:0"
		cfg.Metrics.TokenFile = "metrics.token"
	})
	s := &syncRoundSite{t: t, binary: binary, site: siteDir}
	s.start()
	t.Cleanup(s.stop)
	expectLogged(t, s, warning, 1)
	s.control("reload")
	expectLogged(t, s, warning, 2)
	expectLogged(t, s, short, 0)
	write(short + "s")
	s.control("reload")
	expectLogged(t, s, warning, 2)
	// Without the listener nobody can try a token.
	write(short)
	s.control("config", "set", "web.enabled", "false")
	expectLogged(t, s, warning, 2)
}
