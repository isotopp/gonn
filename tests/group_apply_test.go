package tests

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// groupApplyCommand runs gonn operator group apply with input on stdin.
func groupApplyCommand(t *testing.T, binary, site, input string, wantSuccess bool) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), daemonGuard())
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "operator", "group", "apply", "--site", site)
	cmd.Stdin = strings.NewReader(input)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil || (err == nil) != wantSuccess {
		t.Fatalf("gonn operator group apply: %v\n%s", err, output)
	}
	return string(output)
}

func readGroupsFile(t *testing.T, site string) ([]byte, uint64) {
	t.Helper()
	path := filepath.Join(site, "groups.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return data, info.Sys().(*syscall.Stat_t).Ino
}

// groupsFileWatch samples groups.yaml until stopped and records every
// distinct content and inode it saw.
type groupsFileWatch struct {
	stop     chan struct{}
	done     sync.WaitGroup
	contents map[[sha256.Size]byte]struct{}
	inodes   map[uint64]struct{}
}

func watchGroupsFile(site string) *groupsFileWatch {
	w := &groupsFileWatch{
		stop:     make(chan struct{}),
		contents: map[[sha256.Size]byte]struct{}{},
		inodes:   map[uint64]struct{}{},
	}
	path := filepath.Join(site, "groups.yaml")
	w.done.Go(func() {
		for {
			if file, err := os.Open(path); err == nil {
				if info, err := file.Stat(); err == nil {
					w.inodes[info.Sys().(*syscall.Stat_t).Ino] = struct{}{}
				}
				var data bytes.Buffer
				if _, err := data.ReadFrom(file); err == nil {
					w.contents[sha256.Sum256(data.Bytes())] = struct{}{}
				}
				_ = file.Close()
			}
			select {
			case <-w.stop:
				return
			default:
			}
		}
	})
	return w
}

func (w *groupsFileWatch) finish() {
	close(w.stop)
	w.done.Wait()
}

// TestGroupApplyMatchesSingleCommands runs the same changes once as single
// group commands and once as one batch on a second site, and compares the
// catalogues and files.
func TestGroupApplyMatchesSingleCommands(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	single := shortControlTestDir(t)
	batch := shortControlTestDir(t)
	for _, site := range []string{single, batch} {
		initControlTestSite(t, binary, site)
	}
	stopSingle := startControlTestDaemon(t, binary, single)
	defer stopSingle()
	stopBatch := startControlTestDaemon(t, binary, batch)
	defer stopBatch()

	for _, site := range []string{single, batch} {
		controlTestCommand(t, binary, site, true, "operator", "group", "add", "comp.old")
		controlTestCommand(t, binary, site, true, "operator", "group", "add", "comp.mod", "--moderated")
		controlTestCommand(t, binary, site, true, "operator", "group", "add", "comp.keep")
		controlTestCommand(t, binary, site, true, "operator", "group", "add", "comp.flip")
	}

	controlTestCommand(t, binary, single, true, "operator", "group", "add", "comp.new")
	controlTestCommand(t, binary, single, true, "operator", "group", "add", "comp.new.moderated", "--moderated")
	controlTestCommand(t, binary, single, true, "operator", "group", "remove", "comp.old")
	controlTestCommand(t, binary, single, true, "operator", "group", "moderate", "comp.mod", "false")
	controlTestCommand(t, binary, single, true, "operator", "group", "moderate", "comp.flip", "true")

	before, beforeInode := readGroupsFile(t, batch)
	watch := watchGroupsFile(batch)
	output := groupApplyCommand(t, binary, batch, strings.Join([]string{
		"# bring comp in line",
		"add comp.new",
		"",
		"  add\tcomp.new.moderated   moderated  ",
		"remove comp.old  # no longer listed",
		"moderate comp.mod false",
		"moderate comp.flip true",
		"",
	}, "\n"), true)
	watch.finish()
	if !strings.Contains(output, "5 changes") {
		t.Fatalf("apply output = %q, want a summary of 5 changes", output)
	}

	want := controlTestCommand(t, binary, single, true, "operator", "group", "list")
	if got := controlTestCommand(t, binary, batch, true, "operator", "group", "list"); got != want {
		t.Fatalf("catalogue after the batch = %q, after single commands = %q", got, want)
	}
	singleFile, _ := readGroupsFile(t, single)
	after, afterInode := readGroupsFile(t, batch)
	if !bytes.Equal(after, singleFile) {
		t.Fatalf("groups.yaml after the batch:\n%s\nafter single commands:\n%s", after, singleFile)
	}
	if afterInode == beforeInode {
		t.Fatal("groups.yaml was not replaced")
	}
	assertOneGroupsWrite(t, watch, before, after, beforeInode, afterInode)
}

// assertOneGroupsWrite checks that the watch saw groups.yaml only in its
// state before and after the batch: one replacement, no intermediate file.
func assertOneGroupsWrite(t *testing.T, watch *groupsFileWatch, before, after []byte, beforeInode, afterInode uint64) {
	t.Helper()
	for sum := range watch.contents {
		if sum != sha256.Sum256(before) && sum != sha256.Sum256(after) {
			t.Fatal("groups.yaml held an intermediate catalogue during the batch")
		}
	}
	for inode := range watch.inodes {
		if inode != beforeInode && inode != afterInode {
			t.Fatalf("groups.yaml was replaced more than once during the batch: inodes %v", watch.inodes)
		}
	}
}

// TestGroupApplyRejectsWholeBatch sends a batch with valid lines and one of
// each kind of invalid line, and checks that every invalid line is named and
// nothing changed.
func TestGroupApplyRejectsWholeBatch(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "comp.carried")
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "comp.other", "--moderated")
	list := controlTestCommand(t, binary, site, true, "operator", "group", "list")
	before, beforeInode := readGroupsFile(t, site)

	input := strings.Join([]string{
		"add comp.fine",              // 1 valid
		"add comp.carried",           // 2 already carried
		"remove comp.missing",        // 3 not carried
		"moderate comp.missing true", // 4 same group as line 3
		"add comp..bad",              // 5 invalid name
		"frob comp.carried",          // 6 unknown change
		"moderate comp.other maybe",  // 7 not a moderation state
		"add comp.x unmoderated",     // 8 bad add syntax
		"remove",                     // 9 missing name
		"# comment",                  // 10
		"add comp.fine moderated",    // 11 same group twice
		"moderate comp.other false",  // 12 valid
	}, "\n") + "\n"
	output := groupApplyCommand(t, binary, site, input, false)
	for _, line := range []int{2, 3, 4, 5, 6, 7, 8, 9, 11} {
		if !strings.Contains(output, fmt.Sprintf("line %d:", line)) {
			t.Errorf("apply output does not name line %d:\n%s", line, output)
		}
	}
	for _, line := range []int{1, 10, 12} {
		if strings.Contains(output, fmt.Sprintf("line %d:", line)) {
			t.Errorf("apply output names valid line %d:\n%s", line, output)
		}
	}

	if got := controlTestCommand(t, binary, site, true, "operator", "group", "list"); got != list {
		t.Fatalf("rejected batch changed the catalogue: %q, want %q", got, list)
	}
	after, afterInode := readGroupsFile(t, site)
	if !bytes.Equal(after, before) || afterInode != beforeInode {
		t.Fatal("rejected batch rewrote groups.yaml")
	}
}

// TestGroupApplyLargeBatch adds and then removes 30,000 groups, a batch far
// larger than one control request held before, with one write each.
func TestGroupApplyLargeBatch(t *testing.T) {
	t.Parallel()
	const count = 30000
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.keep")

	var adds, removes strings.Builder
	for i := range count {
		fmt.Fprintf(&adds, "add big.hierarchy.group%05d\n", i)
		fmt.Fprintf(&removes, "remove big.hierarchy.group%05d\n", i)
	}
	if adds.Len() <= 64<<10 {
		t.Fatalf("batch of %d bytes is not larger than the old request limit", adds.Len())
	}

	before, beforeInode := readGroupsFile(t, site)
	watch := watchGroupsFile(site)
	groupApplyCommand(t, binary, site, adds.String(), true)
	watch.finish()
	after, afterInode := readGroupsFile(t, site)
	assertOneGroupsWrite(t, watch, before, after, beforeInode, afterInode)
	list := controlTestCommand(t, binary, site, true, "operator", "group", "list")
	if lines := strings.Count(list, "\n"); lines != count+1 {
		t.Fatalf("catalogue holds %d groups after the batch, want %d", lines, count+1)
	}
	if !strings.Contains(list, "big.hierarchy.group29999\tunmoderated\n") {
		t.Fatal("last group of the batch is not carried")
	}

	groupApplyCommand(t, binary, site, removes.String(), true)
	if list := controlTestCommand(t, binary, site, true, "operator", "group", "list"); list != "local.keep\tunmoderated\n" {
		t.Fatalf("catalogue after removing the batch = %q", list)
	}
}

// TestGroupApplyRefusesOversizedBatch checks that the client refuses a batch
// larger than one control request before sending it.
func TestGroupApplyRefusesOversizedBatch(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.keep")
	before, beforeInode := readGroupsFile(t, site)
	input := strings.Repeat("add big.hierarchy.oversized.group\n", (9<<20)/34)
	if output := groupApplyCommand(t, binary, site, input, false); !strings.Contains(output, "control request limit") {
		t.Fatalf("oversized batch output = %q, want the request limit named", output)
	}
	after, afterInode := readGroupsFile(t, site)
	if !bytes.Equal(after, before) || afterInode != beforeInode {
		t.Fatal("refused batch rewrote groups.yaml")
	}
}
