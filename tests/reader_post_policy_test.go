package tests

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	// The test names its command helper control.
	controlsocket "gonn/internal/control"
)

func TestReaderPostStorageWaitDoesNotBlockStatus(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_SYNC_INTERVAL", "50ms")
	binary := buildFaultsTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	defer startControlTestDaemon(t, binary, site)()
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	control("config", "set", "path-identity", "submit.example.net")
	control("group", "add", "local.one")
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	control("reader", "add", "reader-fixture", "--groups", "local.one", "--password-file", secret)
	control("config", "set", "reader.implicit-tls", "127.0.0.1:0")
	control("config", "set", "reader.enabled", "true")

	conn, reader := connectReaderFixture(t, site, transitTestAddress(t, control("stats"), "reader implicit TLS"), false)
	defer conn.Close()
	readerFixtureAuth(t, conn, reader, "reader-fixture", "fixture-reader", 281)
	// The buffer's first article also writes whose turn it is, which is refused
	// on a full disk.
	browseResponse(t, conn, reader, "POST", "340")
	sendIHAVEBody(t, conn, reader, "From: reader@example.net\r\nSubject: First\r\nNewsgroups: local.one\r\n\r\nFixture body.\r\n", 240)

	// The article store holds a write that finds the disk full, and the filing
	// with it.
	defer setFaults(t, site)
	reply := holdFiling(t, site, func() string {
		return postOne(conn, reader, "From: reader@example.net\r\nSubject: Concurrent reader\r\nNewsgroups: local.one\r\n\r\nFixture body.\r\n")
	})

	// The control socket answers while the post waits; it would hang if
	// the wait blocked it.
	ctx, cancel := context.WithTimeout(t.Context(), daemonGuard())
	status, err := controlsocket.Exchange(ctx, site, controlsocket.Request{Action: "stats"})
	cancel()
	if err != nil || !strings.Contains(string(status.Data), `"uptime_seconds"`) {
		t.Fatalf("status while post is waiting on storage: %s, %v", status.Data, err)
	}
	setFaults(t, site)
	select {
	case line := <-reply:
		if !strings.HasPrefix(line, "240 ") {
			t.Fatalf("post did not complete after storage became writable: %s", line)
		}
	case <-time.After(daemonGuard()):
		t.Fatal("post remained blocked after storage became writable")
	}
}
