package main

import (
	"bytes"
	"strings"
	"testing"
)

// help returns the help gonn prints for args.
func help(t *testing.T, args ...string) string {
	t.Helper()
	root := command()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(append(args, "--help"))
	if err := root.Execute(); err != nil {
		t.Fatalf("gonn %v --help: %v", args, err)
	}
	return out.String()
}

// The help of config set lists every key that reload applies, by section,
// from the settings table; the restart-only sections are not among them.
func TestConfigSetHelpListsTheSettableSections(t *testing.T) {
	out := help(t, "config", "set")
	for _, line := range []string{
		"  path-identity, mail-complaints-to\n",
		"  nntp: enabled, implicit-tls, starttls\n",
		"  reader: enabled, posts-per-hour, moderated-posts-per-hour, max-sessions-per-account\n",
		"  web: enabled, address, peers, readers, admin, show-version, login-wait, max-connections-per-address, trusted-proxies\n",
		"  metrics: token-file, enabled, address\n",
		"  articles: max-bytes, history-window, expire-at, crosspost-limit, owner-withdrawal-window, junk, strict-cancels\n",
		"  spam: exempt-moderated, crosspost, crosspost-limit, binary, binary-groups, body, body-limit, body-followup-limit, sender, sender-limit, host, host-limit\n",
		"  tls: certificate, key\n",
		"  login: deadline\n",
		"  mail: server, username, password-file, from, timeout, ca-file\n",
	} {
		if !strings.Contains(out, line) {
			t.Errorf("config set --help lacks %q:\n%s", line, out)
		}
	}
	for _, section := range []string{"transit:", "concurrency:", "sync:", "metadata:", "check-at-start", "lockout", "max-sessions-per-address", "paths:", "outbound-window", "storage-interval"} {
		if strings.Contains(out, section) {
			t.Errorf("config set --help lists %s, which takes effect at a restart:\n%s", section, out)
		}
	}
}

// serve has a flag for every older site.yaml key; a boolean flag needs no
// value.
func TestServeHasAFlagForEveryOlderSiteYAMLKey(t *testing.T) {
	out := help(t, "serve")
	for _, flag := range []string{
		"--path-identity string", "--mail-complaints-to string", "--nntp.enabled", "--nntp.implicit-tls address",
		"--articles.max-bytes integer", "--articles.history-window duration", "--tls.key string", "GONN_ARTICLES_MAX_BYTES",
	} {
		if !strings.Contains(out, flag) {
			t.Errorf("serve --help lacks %q:\n%s", flag, out)
		}
	}
	if strings.Contains(out, "--nntp.enabled boolean") {
		t.Errorf("--nntp.enabled asks for a value:\n%s", out)
	}
	for _, removed := range []string{"--transit.enabled", "--transit.implicit-tls", "--transit.starttls", "--reader.implicit-tls", "--reader.starttls"} {
		if strings.Contains(out, removed) {
			t.Errorf("serve still has %s:\n%s", removed, out)
		}
	}
	if strings.Contains(out, "--paths.") {
		t.Errorf("serve has a flag for a path:\n%s", out)
	}
}

// config set refuses a listener key of the transit or reader service, and
// names the key of the one listener pair that replaces it.
func TestConfigSetRefusesARemovedKeyNamingItsReplacement(t *testing.T) {
	for old, replacement := range map[string]string{
		"transit.enabled":      "nntp.enabled",
		"transit.implicit-tls": "nntp.implicit-tls",
		"transit.starttls":     "nntp.starttls",
		"reader.implicit-tls":  "nntp.implicit-tls",
		"reader.starttls":      "nntp.starttls",
	} {
		_, err := (&daemon{}).setConfig([]string{old, "127.0.0.1:2119"})
		if err == nil || !strings.Contains(err.Error(), old) || !strings.Contains(err.Error(), replacement) {
			t.Errorf("config set %s: %v; want it refused, naming %s", old, err, replacement)
		}
	}
}
