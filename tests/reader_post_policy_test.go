package tests

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	// The test names its command helper control.
	controlsocket "gonn/internal/control"
	"gonn/internal/metadata"
)

func TestReaderPostStorageWaitDoesNotBlockStatus(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	defer startControlTestDaemon(t, binary, site)()
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	control("operator", "config", "set", "path-identity", "submit.example.net")
	control("operator", "group", "add", "local.one")
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	control("user", "add", "reader-fixture", "--groups", "local.one", "--password-file", secret)
	control("operator", "config", "set", "reader.implicit-tls", "127.0.0.1:0")
	control("operator", "config", "set", "reader.enabled", "true")

	db, err := sql.Open("sqlite", filepath.Join(site, "storage", metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	writeLock, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer writeLock.Close()
	if _, err := writeLock.ExecContext(t.Context(), "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	defer writeLock.ExecContext(context.Background(), "ROLLBACK")

	conn, reader := connectReaderFixture(t, site, transitTestAddress(t, control("stats"), "reader implicit TLS"), false)
	defer conn.Close()
	readerFixtureAuth(t, conn, reader, "reader-fixture", "fixture-reader", 281)
	browseResponse(t, conn, reader, "POST", "340")
	if _, err := fmt.Fprint(conn, "From: reader@example.net\r\nSubject: Concurrent reader\r\nNewsgroups: local.one\r\n\r\nFixture body.\r\n.\r\n"); err != nil {
		t.Fatal(err)
	}
	reply := make(chan string, 1)
	go func() {
		line, err := reader.ReadString('\n')
		if err != nil {
			line = err.Error()
		}
		reply <- line
	}()
	// Nothing marks a post that does not complete: watch for a while.
	select {
	case line := <-reply:
		t.Fatalf("post completed while storage was locked: %s", line)
	case <-time.After(daemonWait(300 * time.Millisecond)):
	}

	// The control socket answers while the post waits; it would hang if
	// the wait blocked it.
	ctx, cancel := context.WithTimeout(t.Context(), daemonGuard())
	status, err := controlsocket.Call(ctx, site, controlsocket.Request{Action: "stats"})
	cancel()
	if err != nil || !strings.Contains(status, "gonn is running") {
		t.Fatalf("status while post is waiting on storage: %q, %v", status, err)
	}
	if _, err := writeLock.ExecContext(t.Context(), "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	select {
	case line := <-reply:
		if !strings.HasPrefix(line, "240 ") {
			t.Fatalf("post did not complete after storage became writable: %s", line)
		}
	case <-time.After(daemonGuard()):
		t.Fatal("post remained blocked after releasing storage")
	}
}
