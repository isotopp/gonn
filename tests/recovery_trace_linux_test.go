//go:build linux

package tests

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/spool"
)

// This runs only when strace is installed. The test traces the production
// component Open calls without including fixture creation, lookup, or close.
func TestRecoveryReadsFixedTails(t *testing.T) {
	tracer, err := exec.LookPath("strace")
	if err != nil {
		t.Skip("Linux recovery I/O comparison requires strace")
	}
	dir := t.TempDir()
	smallBuffer, bigBuffer := recoverySpoolFixtures(t, dir)
	before := traceRecoveryReads(t, tracer, smallBuffer)
	after := traceRecoveryReads(t, tracer, bigBuffer)
	// A 36-byte file header and two 52-byte cursor copies (version 2
	// cursors, which hold the range of the records still on disk).
	if after != before || before.bytes != 140 {
		t.Fatalf("cycbuff expected 140 bytes for fixed recovery headers, before=%+v after=%+v", before, after)
	}
	t.Logf("cycbuff reopen, 0 vs 512 older records: %d reads, %d bytes each", before.calls, before.bytes)

}

type recoveryIO struct {
	calls int
	bytes int64
}

var recoveryRead = regexp.MustCompile(`(?:pread64|preadv|read).* = ([0-9]+)`)

func traceRecoveryReads(t *testing.T, tracer, path string) recoveryIO {
	t.Helper()
	trace := filepath.Join(t.TempDir(), "read.trace")
	cmd := exec.CommandContext(t.Context(), tracer, "-f", "-qq", "-y", "-e", "trace=read,pread64,preadv,mmap", "-P", path,
		"-o", trace, os.Args[0], "-test.run=^TestRecoveryOpenSubprocess$")
	cmd.Env = append(os.Environ(), "GONN_RECOVERY_PROBE_PATH="+path)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("trace recovery of %s: %v\n%s", path, err, output)
	}
	output, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}

	var result recoveryIO
	for line := range strings.SplitSeq(string(output), "\n") {
		if strings.Contains(line, "mmap(") {
			t.Fatalf("data file was memory mapped, which this read measurement cannot count: %s", line)
		}
		parts := recoveryRead.FindStringSubmatch(line)
		if len(parts) == 0 {
			continue
		}
		n, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		result.calls++
		result.bytes += n
	}
	return result
}

func TestRecoveryOpenSubprocess(t *testing.T) {
	path := os.Getenv("GONN_RECOVERY_PROBE_PATH")
	if path == "" {
		t.Skip("recovery probe subprocess")
	}
	if _, err := spool.Open(path); err != nil {
		t.Fatal(err)
	}
	// Releasing the process descriptor without a Close keeps
	// shutdown reads out of the recovery count.
	os.Exit(0)
}

func recoverySpoolFixtures(t *testing.T, dir string) (string, string) {
	t.Helper()
	large := filepath.Join(dir, "spool-large.cycbuff")
	small := filepath.Join(dir, "spool-small.cycbuff")
	if err := spool.Create(large, 2<<20); err != nil {
		t.Fatal(err)
	}
	b, err := spool.Open(large)
	if err != nil {
		t.Fatal(err)
	}
	var oldest, surviving, torn spool.Token
	for i := range 514 {
		token, err := b.Store(bytes.Repeat([]byte{'a'}, 512))
		if err != nil {
			t.Fatal(err)
		}
		switch i {
		case 0:
			oldest = token
		case 512:
			surviving = token
		case 513:
			torn = token
		}
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(large)
	if err != nil {
		t.Fatal(err)
	}
	const recordStart = 3 * 4096
	const recordHeader = 28
	// Both snapshots have the same cursor slots, surviving last record,
	// and torn newest payload. Only their older retained records differ.
	data[recordStart+torn.Position+recordHeader] ^= 0xff
	if err := os.WriteFile(large, data, 0600); err != nil {
		t.Fatal(err)
	}
	clear(data[recordStart : recordStart+surviving.Position])
	if err := os.WriteFile(small, data, 0600); err != nil {
		t.Fatal(err)
	}

	for _, fixture := range []struct {
		path string
		old  bool
	}{{small, false}, {large, true}} {
		buffer, err := spool.Open(fixture.path)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range []struct {
			token spool.Token
			valid bool
		}{{oldest, fixture.old}, {surviving, true}, {torn, false}} {
			if got, err := buffer.Available(entry.token); err != nil || got != entry.valid {
				t.Fatalf("fixture %s token at %d availability = %v, %v; want %v", fixture.path, entry.token.Position, got, err, entry.valid)
			}
		}
		if err := buffer.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return small, large
}
