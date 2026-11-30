package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestBootstrapExecutable(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "gonn")
	build := exec.Command("go", "build", "-o", binary, ".")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build gonn: %v\n%s", err, output)
	}

	site := filepath.Join(shortControlTestDir(t), "generated")
	run := func(args ...string) string {
		t.Helper()
		output, err := exec.Command(binary, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("gonn %v: %v\n%s", args, err, output)
		}
		return string(output)
	}
	run("init", "--site", site)
	t.Run("allocates the default cycbuff", func(t *testing.T) {
		const size = 1 << 30
		info, err := os.Stat(filepath.Join(site, "storage", "default.cycbuff"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() != size {
			t.Fatalf("cycbuff size = %d, want %d", info.Size(), size)
		}
		if allocated := info.Sys().(*syscall.Stat_t).Blocks * 512; allocated < size {
			t.Fatalf("cycbuff allocated %d bytes, want at least %d", allocated, size)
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
	t.Run("rejects mismatched credentials", func(t *testing.T) {
		other := filepath.Join(t.TempDir(), "other")
		run("init", "--site", other)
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
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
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

func checkCommandFails(t *testing.T, binary string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, binary, args...).CombinedOutput()
	if err == nil || ctx.Err() != nil || strings.Contains(string(output), "gonn ready") {
		t.Fatalf("expected immediate failure, got %v: %s", err, output)
	}
}
