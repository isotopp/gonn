package tests

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/management"
)

func TestConfigureFeedDirections(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()

	secretFile := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secretFile, []byte("fixture-password\n"), 0600); err != nil {
		t.Fatal(err)
	}
	set := func(args ...string) {
		t.Helper()
		controlTestCommand(t, binary, site, true, append(args, "--password-file", secretFile)...)
	}
	set("peer", "inbound", "set", "up", "up-login")
	set("peer", "outbound", "set", "down", "news.example.org:563", "down-login")
	set("peer", "inbound", "set", "both", "both-in")
	set("peer", "outbound", "set", "both", "news.example.net:563", "both-out")

	controlTestCommand(t, binary, site, true, "reload")
	list := controlTestCommand(t, binary, site, true, "peer", "list")
	want := "both\tinbound,outbound\ndown\toutbound\nup\tinbound\n"
	if list != want {
		t.Fatalf("after reload got peers %q, want %q", list, want)
	}
	status := controlTestCommand(t, binary, site, true, "peer", "status", "both")
	if !strings.Contains(status, "news.example.net:563") || strings.Contains(status, "fixture-password") {
		t.Fatalf("outbound status missing address or exposed password: %q", status)
	}

	// Changing only the connections needs no address, login or password.
	controlTestCommand(t, binary, site, true, "peer", "outbound", "set", "both", "--connections", "8")
	if refused := controlTestCommand(t, binary, site, false, "peer", "outbound", "set", "both", "--connections", "17"); !strings.Contains(refused, "range 1–16") {
		t.Fatalf("17 connections were refused with %q; want the range", refused)
	}
	want = strings.Replace(status, "at most 4", "at most 8", 1)
	if got := controlTestCommand(t, binary, site, true, "peer", "status", "both"); got != want {
		t.Fatalf("status after changing the connections = %q; want %q", got, want)
	}
	if document, err := os.ReadFile(filepath.Join(site, "peers", "both", "identity.yaml")); err != nil || !strings.Contains(string(document), "password: fixture-password\n") {
		t.Fatalf("changing the connections lost the password (read error %v)", err)
	}
}

func TestRotatePeerCredentials(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()

	rotate := func(secret string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), daemonGuard())
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, "--site", site, "peer", "inbound", "set", "up", "feed", "--password-file", "-")
		cmd.Stdin = strings.NewReader(secret + "\n")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("rotate peer: %v: %s", err, output)
		}
	}
	rotate("first-fixture-secret")
	rotate("second-fixture-secret")
	controlTestCommand(t, binary, site, true, "reload")

	peerRoot := filepath.Join(site, "peers")
	path := filepath.Join(peerRoot, "up", "identity.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("fixture-secret")) || !bytes.Contains(data, []byte("$argon2id$")) {
		t.Fatal("identity YAML did not store only the inbound verifier")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0600 {
		t.Fatalf("identity YAML mode = %o, want 0600", mode)
	}

	registry, err := management.LoadPeerRegistry(peerRoot, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := registry.AuthenticateInbound("feed", "first-fixture-secret"); ok {
		t.Fatal("the old password still authenticates")
	}
	if identity, ok := registry.AuthenticateInbound("feed", "second-fixture-secret"); !ok || identity.Peer != "up" || identity.Username != "feed" {
		t.Fatalf("new password failed to resolve the scoped peer identity: %+v, %v", identity, ok)
	}
}

func TestRejectedPeerChangesLeaveActiveAgreement(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()

	secretFile := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secretFile, []byte("fixture-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, true, "peer", "inbound", "set", "both", "shared-login", "--password-file", secretFile)
	controlTestCommand(t, binary, site, true, "peer", "outbound", "set", "both", "news.example.net:563", "out-login", "--password-file", secretFile)
	want := controlTestCommand(t, binary, site, true, "peer", "status", "both")

	controlTestCommand(t, binary, site, false, "peer", "inbound", "set", "other", "shared-login", "--password-file", secretFile)
	controlTestCommand(t, binary, site, false, "peer", "outbound", "set", "both", "news.example.net:99999", "out-login", "--password-file", secretFile)
	controlTestCommand(t, binary, site, false, "peer", "outbound", "set", "../outside", "news.example.net:563", "out-login", "--password-file", secretFile)
	controlTestCommand(t, binary, site, false, "peer", "status", "other")

	path := filepath.Join(site, "peers", "both", "identity.yaml")
	document, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	malformed := bytes.Replace(document, []byte("password: fixture-secret"), []byte("password: [fixture-secret]"), 1)
	if bytes.Equal(malformed, document) {
		t.Fatal("test fixture did not create malformed YAML")
	}
	if err := os.WriteFile(path, malformed, 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"reload"}, {"peer", "outbound", "remove", "both"}} {
		if output := controlTestCommand(t, binary, site, false, args...); strings.Contains(output, "fixture-secret") {
			t.Fatalf("the error of %q exposed a secret", args)
		}
	}
	if status := controlTestCommand(t, binary, site, true, "peer", "status", "both"); status != want {
		t.Fatalf("rejected changes altered the active peer: %q, want %q", status, want)
	}

	writeFile(t, path, string(document))
	controlTestCommand(t, binary, site, true, "peer", "outbound", "remove", "both")
	controlTestCommand(t, binary, site, true, "reload")
	if list := controlTestCommand(t, binary, site, true, "peer", "list"); list != "both\tinbound\n" {
		t.Fatalf("removing outbound affected the inbound agreement: %q", list)
	}
}

// A legacy peer through the daemon: set, shown, paused, kept by a reload and
// removed, with a web account, and no login beside it.
func TestLegacyPeer(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()
	secretFile := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secretFile, []byte("fixture-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gonn := func(ok bool, args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, site, ok, append([]string{"peer"}, args...)...)
	}

	// With addresses only, the daemon does not ask the DNS of this host.
	gonn(true, "legacy", "inbound", "set", "inn", "198.51.100.1", "192.0.2.0/28")
	gonn(true, "legacy", "outbound", "set", "inn", "198.51.100.1")
	gonn(true, "user", "add", "inn", "inn-admin", "--password-file", secretFile)
	gonn(true, "subscription", "limit", "inn", "local.*")
	if refused := gonn(false, "inbound", "set", "inn", "login", "--password-file", secretFile); !strings.Contains(refused, "gonn peer legacy inbound remove inn") {
		t.Errorf("a login for a legacy peer was refused with %q", refused)
	}
	if refused := gonn(false, "legacy", "inbound", "set", "other", "192.0.2.7"); !strings.Contains(refused, "overlaps") {
		t.Errorf("an address of another peer was refused with %q", refused)
	}
	gonn(true, "pause", "inn")
	controlTestCommand(t, binary, site, true, "reload")
	if list := gonn(true, "list"); list != "inn\tlegacy,inbound,outbound\t198.51.100.1,192.0.2.0/28\n" {
		t.Errorf("peer list = %q", list)
	}
	status := gonn(true, "status", "inn")
	for _, want := range []string{"inbound: paused (legacy, from 198.51.100.1, 192.0.2.0/28)\n", "outbound: paused (198.51.100.1:119 legacy)\n"} {
		if !strings.Contains(status, want) {
			t.Errorf("peer status %q lacks %q", status, want)
		}
	}
	gonn(true, "legacy", "inbound", "remove", "inn")
	gonn(true, "remove", "inn")
	if list := gonn(true, "list"); list != "" {
		t.Errorf("after the removal, peer list = %q", list)
	}
}
