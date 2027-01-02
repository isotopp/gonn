package tests

import (
	"os"
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/isotopp/gonn/internal/peers"
)

func TestOperatorWidensPeerSubscriptionLimits(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()

	configureSubscriptionPeer(t, binary, site)
	runSubscriptionCLI(t, binary, site, true, "limit", "down", "comp.*,!comp.test")
	runSubscriptionCLI(t, binary, site, true, "request", "down", "comp.*,kiel.*")
	limits, requested, effective := activeSubscription(t, binary, site)
	if limits != "comp.*,!comp.test" || requested != "comp.*,kiel.*" {
		t.Fatalf("active subscription = %q / %q", limits, requested)
	}
	checkEffective(t, effective, true, "comp.lang.go")
	checkEffective(t, effective, false, "comp.test", "kiel.local")

	runSubscriptionCLI(t, binary, site, true, "limit", "down", "comp.*,kiel.*,!comp.test")
	_, requested, effective = activeSubscription(t, binary, site)
	if requested != "comp.*,kiel.*" {
		t.Fatalf("widening the limit changed the request: %q", requested)
	}
	checkEffective(t, effective, true, "comp.test", "kiel.local")
	checkEffective(t, effective, false, "comp.test")

	runSubscriptionCLI(t, binary, site, false, "request", "down", "bad..pattern")
	_, requested, effective = activeSubscription(t, binary, site)
	if requested != "comp.*,kiel.*" {
		t.Fatalf("invalid request changed the active request: %q", requested)
	}
	checkEffective(t, effective, true, "kiel.local")
}

func configureSubscriptionPeer(t *testing.T, binary, site string) {
	t.Helper()
	secretFile := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secretFile, []byte("fixture-password\n"), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, true,
		"peer", "outbound", "set", "down", "127.0.0.1:1", "down-login", "--password-file", secretFile)
}

func runSubscriptionCLI(t *testing.T, binary, site string, success bool, args ...string) string {
	t.Helper()
	return controlTestCommand(t, binary, site, success, append([]string{"peer", "subscription"}, args...)...)
}

func activeSubscription(t *testing.T, binary, site string) (string, string, peers.EffectiveSubscription) {
	t.Helper()
	output := runSubscriptionCLI(t, binary, site, true, "show", "down")
	var active struct {
		Allowed   string `yaml:"allowed"`
		Requested string `yaml:"requested"`
		Effective struct {
			Allowed   string `yaml:"allowed"`
			Requested string `yaml:"requested"`
		} `yaml:"effective"`
	}
	if err := yaml.Unmarshal([]byte(output), &active); err != nil {
		t.Fatal(err)
	}
	policy, err := peers.CompileEffectiveSubscription(active.Effective.Allowed, active.Effective.Requested)
	if err != nil {
		t.Fatal(err)
	}
	return active.Allowed, active.Requested, policy
}

func checkEffective(t *testing.T, policy peers.EffectiveSubscription, want bool, names ...string) {
	t.Helper()
	if got := policy.MatchAny(names); got != want {
		t.Fatalf("effective selection of %v = %v, want %v", names, got, want)
	}
}

func TestStartupUsesLastCompleteEffectiveSubscription(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	configureSubscriptionPeer(t, binary, site)
	runSubscriptionCLI(t, binary, site, true, "limit", "down", "comp.*")
	runSubscriptionCLI(t, binary, site, true, "request", "down", "comp.lang.*")
	stop()

	dir := filepath.Join(site, "peers", "down")
	write := func(filename, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, filename), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("allowed.yaml", "groups: local.*\n")
	write("requested.yaml", "groups: local.policy\n")
	write(".effective.yaml.tmp-interrupted", "allowed: '*'\nrequested: '*'\n")
	stop = startControlTestDaemon(t, binary, site)
	defer stop()

	allowed, requested, effective := activeSubscription(t, binary, site)
	if allowed != "local.*" || requested != "local.policy" {
		t.Fatalf("startup altered the complete source files: %q / %q", allowed, requested)
	}
	checkEffective(t, effective, true, "comp.lang.go")
	checkEffective(t, effective, false, "local.policy", "misc.orphan")

	controlTestCommand(t, binary, site, true, "reload")
	_, _, effective = activeSubscription(t, binary, site)
	checkEffective(t, effective, true, "local.policy")
	checkEffective(t, effective, false, "comp.lang.go", "local.other", "misc.orphan")

	write("allowed.yaml", "groups: bad..pattern\n")
	controlTestCommand(t, binary, site, false, "reload")
	_, _, effective = activeSubscription(t, binary, site)
	checkEffective(t, effective, true, "local.policy")
}
