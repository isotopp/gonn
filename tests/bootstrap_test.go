package tests

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
)

func TestBootstrapExecutable(t *testing.T) {
	t.Parallel()
	binary, err := buildGonn(t.TempDir())
	if err != nil {
		t.Fatalf("build gonn: %v", err)
	}

	site := filepath.Join(shortControlTestDir(t), "generated")
	run := func(args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), daemonGuard())
		defer cancel()
		output, err := exec.CommandContext(ctx, binary, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("gonn %v: %v\n%s", args, err, output)
		}
		return string(output)
	}
	run("init", "--site", site)
	t.Run("allocates the cycbuffs", func(t *testing.T) {
		for name, size := range map[string]int64{"default": 1 << 30, "junk": 256 << 20, "spam": 64 << 20} {
			info, err := os.Stat(filepath.Join(site, "storage", name+".cycbuff"))
			if err != nil {
				t.Fatal(err)
			}
			if info.Size() != size {
				t.Errorf("size of cycbuff %s = %d, want %d", name, info.Size(), size)
			}
			if allocated := info.Sys().(*syscall.Stat_t).Blocks * 512; allocated < size {
				t.Errorf("cycbuff %s allocated %d bytes, want at least %d", name, allocated, size)
			}
		}
	})
	cert := filepath.Join(site, "tls", "cert.pem")
	key := filepath.Join(site, "tls", "key.pem")
	if _, err := tls.LoadX509KeyPair(cert, key); err != nil {
		t.Fatal(err)
	}

	t.Run("starts with generated credentials", func(t *testing.T) {
		configureEphemeralTransit(t, site)
		checkServe(t, binary, site)
	})
	t.Run("starts with supplied credentials", func(t *testing.T) {
		externalSite := filepath.Join(shortControlTestDir(t), "supplied")
		run("init", "--site", externalSite, "--tls-cert", cert, "--tls-key", key)
		configureEphemeralTransit(t, externalSite)
		checkServe(t, binary, externalSite)
	})
	other, storage := filepath.Join(shortControlTestDir(t), "other"), filepath.Join(t.TempDir(), "data")
	run("init", "--site", other, "--storage", storage)
	t.Run("keeps an article in the given storage directory", func(t *testing.T) {
		configureEphemeralTransit(t, other)
		checkKeepsArticle(t, binary, other)
		if _, err := os.Stat(filepath.Join(storage, articles.Dirname)); err != nil {
			t.Error(err)
		}
		if _, err := os.Stat(filepath.Join(other, "storage")); !os.IsNotExist(err) {
			t.Errorf("a storage directory in the site directory: %v", err)
		}
	})
	t.Run("rejects mismatched credentials", func(t *testing.T) {
		checkCommandFails(t, binary, "init", "--site", filepath.Join(t.TempDir(), "bad"), "--tls-cert", cert, "--tls-key", filepath.Join(other, "tls", "key.pem"))
	})
	t.Run("rejects missing and invalid configuration", func(t *testing.T) {
		checkCommandFails(t, binary, "serve", "--site", t.TempDir())
		f, err := os.OpenFile(filepath.Join(site, "site.yaml"), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.WriteString("\nunknown-field: true\n"); err != nil {
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
		checkCommandFails(t, binary, "serve", "--site", site)
	})
}

func checkServe(t *testing.T, binary, site string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), daemonGuard())
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "serve", "--site", site)
	var output bytes.Buffer
	cmd.Stderr = &output
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, len("gonn ready\n"))
	if _, err = io.ReadFull(stdout, buf); err != nil || string(buf) != "gonn ready\n" {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("expected readiness message, got %q (%v): %s", buf, err, &output)
	}
	if err = cmd.Process.Signal(syscall.SIGTERM); err != nil {
		_ = cmd.Wait()
		t.Fatal(err)
	}
	if err = cmd.Wait(); err != nil {
		t.Fatalf("serve shutdown: %v: %s", err, &output)
	}
}

// checkKeepsArticle starts the site, gives it an article, and reads the
// article after a restart.
func checkKeepsArticle(t *testing.T, binary, site string) {
	t.Helper()
	stop := startControlTestDaemon(t, binary, site)
	defer func() { stop() }()
	control := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, site, true, args...)
	}
	control("group", "add", "local.carried")
	control("config", "set", "reader.enabled", "true")
	password := filepath.Join(t.TempDir(), "password")
	writeFile(t, password, "fixture-reader\n")
	control("reader", "add", "reader-fixture", "--groups", "local.carried", "--password-file", password)
	configureIHAVEPeer(t, binary, site)

	const id = "<kept@example.net>"
	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	offerArticle(t, in, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", "kept body\r\n"), 235)
	// A new site keeps articles for unknown groups in junk.
	const unknown = "<unknown@example.net>"
	offerArticle(t, in, reader, unknown, ihaveArticle(unknown, "alt.unknown", time.Now(), "", "junk\r\n"), 235)
	if stats := control("stats"); !strings.Contains(stats, "\narticles junk: 1\n") {
		t.Errorf("stats of a new site:\n%s", stats)
	}
	if list, want := control("storage", "buffer", "list"), "default\tdefault\t1 GiB\tactive\t1\njunk\tjunk\t256 MiB\tactive\t1\nspam\tspam\t64 MiB\tactive\t0\n"; !strings.HasSuffix(list, want) {
		t.Errorf("buffers of a new site:\n%s\nwant\n%s", list, want)
	}
	stop()
	stop = func() {}
	stop = startControlTestDaemon(t, binary, site)

	conn, read := connectReaderFixture(t, site, transitTestAddress(t, control("stats"), "NNTP implicit TLS"), false)
	defer conn.Close()
	readerFixtureAuth(t, conn, read, "reader-fixture", "fixture-reader", 281)
	if lines := browseLines(t, conn, read, "ARTICLE "+id, "220"); !slices.Contains(lines, "kept body") {
		t.Errorf("the article after a restart = %q", lines)
	}
}

func checkCommandFails(t *testing.T, binary string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), daemonGuard())
	defer cancel()
	output, err := exec.CommandContext(ctx, binary, args...).CombinedOutput()
	if err == nil || ctx.Err() != nil || strings.Contains(string(output), "gonn ready") {
		t.Fatalf("expected immediate failure, got %v: %s", err, output)
	}
}
