//go:build linux

package tests

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"gonn/internal/queue"
	"gonn/internal/spool"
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
	before := traceRecoveryReads(t, tracer, "spool", smallBuffer)
	after := traceRecoveryReads(t, tracer, "spool", bigBuffer)
	// A 36-byte file header and two 52-byte cursor copies (version 2
	// cursors, which hold the range of the records still on disk).
	if after != before || before.bytes != 140 {
		t.Fatalf("cycbuff expected 140 bytes for fixed recovery headers, before=%+v after=%+v", before, after)
	}
	t.Logf("cycbuff reopen, 0 vs 512 older records: %d reads, %d bytes each", before.calls, before.bytes)

	smallQueue, smallSize, tail := recoveryQueueFixture(t, dir, "small", 8)
	bigQueue, bigSize, bigTail := recoveryQueueFixture(t, dir, "big", 4096)
	if bigSize <= smallSize*4 || bigTail != tail {
		t.Fatalf("expected a larger checkpointed database with comparable WAL tails: main=%d/%d, wal=%d/%d", smallSize, bigSize, tail, bigTail)
	}
	before = traceRecoveryReads(t, tracer, "queue", smallQueue)
	after = traceRecoveryReads(t, tracer, "queue", bigQueue)
	if before.bytes == 0 || after != before {
		t.Fatalf("queue recovery reads changed with older retained data: before=%+v after=%+v", before, after)
	}
	t.Logf("queue reopen, 8 vs 4096 older entries (%d vs %d checkpointed bytes, %d-byte WAL tails): %d reads, %d bytes each",
		smallSize, bigSize, tail, before.calls, before.bytes)
	verifyQueuePrefix(t, smallQueue, 8)
	verifyQueuePrefix(t, bigQueue, 4096)
}

type recoveryIO struct {
	calls int
	bytes int64
}

var recoveryRead = regexp.MustCompile(`(?:pread64|preadv|read).* = ([0-9]+)`)

func traceRecoveryReads(t *testing.T, tracer, mode, path string) recoveryIO {
	t.Helper()
	trace := filepath.Join(t.TempDir(), "read.trace")
	args := []string{"-f", "-qq", "-y", "-e", "trace=read,pread64,preadv,mmap", "-P", path}
	if mode == "queue" {
		args = append(args, "-P", path+"-wal")
	}
	args = append(args, "-o", trace, os.Args[0], "-test.run=^TestRecoveryOpenSubprocess$")
	cmd := exec.CommandContext(t.Context(), tracer, args...)
	cmd.Env = append(os.Environ(), "GONN_RECOVERY_PROBE_MODE="+mode, "GONN_RECOVERY_PROBE_PATH="+path)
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
	mode := os.Getenv("GONN_RECOVERY_PROBE_MODE")
	path := os.Getenv("GONN_RECOVERY_PROBE_PATH")
	switch mode {
	case "":
		t.Skip("recovery probe subprocess")
	case "spool":
		if _, err := spool.Open(path); err != nil {
			t.Fatal(err)
		}
	case "queue":
		if _, err := queue.Open(t.Context(), path); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("unknown recovery probe: %q", mode)
	}
	// Releasing the process descriptor without a database Close keeps
	// checkpointing and shutdown reads out of the recovery count.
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

var recoveryQueueTime = time.Date(2026, 11, 29, 11, 14, 0, 0, time.UTC)

const recoveryQueueLatest = "<latest@recovery.example>"

func recoveryQueueFixture(t *testing.T, dir, variant string, older int) (string, int, int) {
	t.Helper()
	path := filepath.Join(dir, variant+"-source.sqlite")
	ctx := t.Context()
	store, err := queue.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	for i := range older {
		if err := store.Enqueue(ctx, fmt.Sprintf("<older-%08d@recovery.example>", i), recoveryQueueTime.Add(-time.Hour), time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Enqueue(ctx, recoveryQueueLatest, recoveryQueueTime, time.Time{}); err != nil {
		t.Fatal(err)
	}
	entries, err := store.Newest(ctx, time.Time{}, 1)
	if err != nil || len(entries) != 1 || entries[0].MessageID != recoveryQueueLatest {
		t.Fatalf("newest fixture entry = %v, %v", entries, err)
	}
	if err := store.Defer(ctx, entries, recoveryQueueTime.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = queue.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for _, minutes := range []time.Duration{10, 20} {
		if err := store.Defer(ctx, entries, recoveryQueueTime.Add(minutes*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	copyPath := filepath.Join(dir, variant+"-recovery.sqlite")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copyPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	wal, err := os.ReadFile(path + "-wal")
	if err != nil {
		t.Fatal(err)
	}
	const twoFrames = 32 + 2*(24+4096)
	if len(wal) != twoFrames {
		t.Fatalf("expected two equal-sized WAL frames, got %d bytes", len(wal))
	}
	wal = wal[:len(wal)-17]
	if err := os.WriteFile(copyPath+"-wal", wal, 0600); err != nil {
		t.Fatal(err)
	}
	return copyPath, len(data), len(wal)
}

func verifyQueuePrefix(t *testing.T, path string, older int) {
	t.Helper()
	ctx := t.Context()
	store, err := queue.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	count, err := store.CountWaiting(ctx, time.Time{}, nil)
	if err != nil || count != int64(older+1) {
		t.Fatalf("recovery of %s lost older work: count=%d, %v", path, count, err)
	}
	entries, err := store.NewestEligible(ctx, time.Time{}, recoveryQueueTime.Add(15*time.Minute), 1)
	if err != nil || len(entries) != 1 || entries[0].MessageID != recoveryQueueLatest {
		t.Fatalf("recovery of %s did not preserve the retry from the last complete frame: %v, %v", path, entries, err)
	}
}
