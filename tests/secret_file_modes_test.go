package tests

import (
	"cmp"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/sitefile"
)

// The metrics token file and the TLS private key are refused when group or
// others may read them, at start, on reload and by config set, with the
// rule and message peer files have (S7 of the security review, US-06).
func TestSecretFilesReadableByOthersAreRefused(t *testing.T) {
	t.Parallel()
	for _, secret := range []struct {
		name  string
		file  string
		named string // What the refusal calls it, or empty for the path.
		setup func(t *testing.T, binary, siteDir string)
	}{
		{"metrics token", "metrics.token", "the file of metrics.token-file", func(t *testing.T, _, siteDir string) {
			if err := os.WriteFile(filepath.Join(siteDir, "metrics.token"), []byte("fixture-metrics-token\n"), 0600); err != nil {
				t.Fatal(err)
			}
			editSiteConfig(t, siteDir, func(cfg *site.Config) { cfg.Metrics.TokenFile = "metrics.token" })
		}},
		{"TLS key", "tls/key.pem", "", func(*testing.T, string, string) {}},
	} {
		t.Run(secret.name, func(t *testing.T) {
			binary := buildControlTestBinary(t)
			siteDir := shortControlTestDir(t)
			initControlTestSite(t, binary, siteDir)
			secret.setup(t, binary, siteDir)
			path := filepath.Join(siteDir, secret.file)
			refusal := cmp.Or(secret.named, path) + " must be a private regular file"

			for _, mode := range []os.FileMode{0640, 0604} {
				chmod(t, path, mode)
				if output := serveFails(t, binary, siteDir); !strings.Contains(output, refusal) {
					t.Fatalf("serve with %s at %v: %s; want %q", secret.file, mode, output, refusal)
				}
			}

			chmod(t, path, 0600)
			s := &syncRoundSite{t: t, binary: binary, site: siteDir}
			s.start()
			t.Cleanup(s.stop)

			// A refused reload keeps the old configuration.
			editSiteConfig(t, siteDir, func(cfg *site.Config) { cfg.PathIdentity = "reloaded.example.net" })
			chmod(t, path, 0640)
			if output := controlTestCommand(t, binary, siteDir, false, "reload"); !strings.Contains(output, refusal) {
				t.Fatalf("reload with a group-readable %s: %s; want %q", secret.file, output, refusal)
			}
			if shown := s.control("config", "show"); strings.Contains(shown, "reloaded.example.net") {
				t.Fatalf("a refused reload changed the configuration:\n%s", shown)
			}
			chmod(t, path, 0600)
			s.control("reload")
			if shown := s.control("config", "show"); !strings.Contains(shown, "path-identity: reloaded.example.net") {
				t.Fatalf("reload with a private %s did not apply:\n%s", secret.file, shown)
			}
		})
	}
}

// config set refuses a token file that others may read, since the key is
// live and takes effect without a reload.
func TestConfigSetRefusesAReadableTokenFile(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	siteDir := shortControlTestDir(t)
	initControlTestSite(t, binary, siteDir)
	path := filepath.Join(siteDir, "metrics.token")
	if err := os.WriteFile(path, []byte("fixture-metrics-token\n"), 0644); err != nil {
		t.Fatal(err)
	}
	chmod(t, path, 0644)
	stop := startControlTestDaemon(t, binary, siteDir)
	defer stop()
	output := controlTestCommand(t, binary, siteDir, false, "config", "set", "metrics.token-file", "metrics.token")
	if !strings.Contains(output, "the file of metrics.token-file must be a private regular file") {
		t.Fatalf("config set of a world-readable token file: %s", output)
	}
	if shown := controlTestCommand(t, binary, siteDir, true, "config", "show"); strings.Contains(shown, "metrics.token") {
		t.Fatalf("the refused token file was saved:\n%s", shown)
	}
	chmod(t, path, 0600)
	controlTestCommand(t, binary, siteDir, true, "config", "set", "metrics.token-file", "metrics.token")
}

// editSiteConfig changes site.yaml in place, as an operator editing it
// before a start or a reload would.
func editSiteConfig(t *testing.T, siteDir string, edit func(*site.Config)) {
	t.Helper()
	cfg, err := site.Read(siteDir)
	if err != nil {
		t.Fatal(err)
	}
	edit(&cfg)
	if err := sitefile.ReplaceYAML(sitefile.Path(siteDir, site.File), cfg); err != nil {
		t.Fatal(err)
	}
}

// chmod sets the mode of path, which the umask does not narrow.
func chmod(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// serveFails runs gonn serve, expects it to exit with an error before it
// is ready, and returns its output.
func serveFails(t *testing.T, binary, siteDir string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), daemonGuard())
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "--site", siteDir, "serve")
	cmd.Env = daemonEnviron(t)
	output, err := cmd.CombinedOutput()
	if err == nil || ctx.Err() != nil || strings.Contains(string(output), "gonn ready") {
		t.Fatalf("serve did not fail at once: %v\n%s", err, output)
	}
	return string(output)
}
