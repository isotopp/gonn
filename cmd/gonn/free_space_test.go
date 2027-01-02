package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/faults"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/outbound"
)

// Free space that goes up and down by a byte around the minimum stops admission once,
// and it goes on only with the margin. Each filesystem has its own.
func TestFreeSpaceAroundTheMinimum(t *testing.T) {
	t.Parallel()
	const minimum, margin = 1 << 30, 100 << 20
	c := &freeSpaceCheck{min: minimum}
	for i, step := range []struct {
		first, second uint64
		low           string // The filesystems that have too little.
	}{
		{minimum, minimum, ""}, // Never too low, so the minimum is enough.
		{minimum - 1, minimum, "a"},
		{minimum, minimum, "a"},
		{minimum - 1, minimum, "a"},
		{minimum + margin - 1, minimum - 1, "a b"},
		{minimum + margin, minimum, "b"},
		{minimum, minimum + margin, ""},
		{minimum - 1, minimum, "a"},
	} {
		var low []string
		for _, space := range c.tooLow([]filesystemSpace{{device: 1, dir: "a", free: step.first}, {device: 2, dir: "b", free: step.second}}, nil) {
			low = append(low, space.dir)
		}
		if got := strings.Join(low, " "); got != step.low {
			t.Errorf("step %d: %q has too little; want %q", i, got, step.low)
		}
	}
}

// A filesystem that had too little and cannot be read now still stops admission: nobody
// knows that it has enough.
func TestLowSpaceThatCannotBeRead(t *testing.T) {
	t.Parallel()
	site := t.TempDir()
	database := filepath.Join(site, metadata.Filename)
	create := func() {
		if err := os.WriteFile(database, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	create()
	// No article store, so the database alone stands for the filesystem.
	state := admissionstate.New(slog.New(slog.DiscardHandler))
	c := newFreeSpaceCheck(1<<62, faults.Open(site), site, outbound.New(outbound.Options{Site: site}), state)
	expect := func(when string, want admissionstate.State, reason string) {
		t.Helper()
		c.run()
		if got := state.Snapshot(); got.State != want || !strings.Contains(got.Reason, reason) {
			t.Errorf("%s: %s, %q; want %s, %q", when, got.State, got.Reason, want, reason)
		}
	}
	expect("too little", admissionstate.LowSpace, " free, below ")
	if err := os.Remove(database); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		expect("not to be read", admissionstate.LowSpace, " free and cannot be read now, below ")
	}
	create()
	expect("read again", admissionstate.LowSpace, " free, below ")
	c.min = 1
	expect("enough", admissionstate.Running, "")
	if err := os.Remove(database); err != nil {
		t.Fatal(err)
	}
	expect("not to be read, with enough before", admissionstate.Running, "")
}

func TestTheMarginAboveTheMinimum(t *testing.T) {
	t.Parallel()
	for minimum, want := range map[uint64]uint64{1: 1 + 100<<20, 1 << 30: 1<<30 + 100<<20, 100 << 30: 105 << 30} {
		if got := enoughAfter(minimum); got != want {
			t.Errorf("%d needs %d; want %d", minimum, got, want)
		}
	}
}

// Between the minimum and the margin, the reason says when gonn goes on.
func TestTheReasonForLowSpace(t *testing.T) {
	t.Parallel()
	c := &freeSpaceCheck{min: 1 << 30}
	for free, want := range map[uint64]string{
		500 << 20: "/srv has 500 MiB free, below 1 GiB",
		1 << 30:   "/srv has 1 GiB free, gonn goes on at 1.1 GiB",
	} {
		if got := c.describe([]filesystemSpace{{device: 1, dir: "/srv", free: free}}, true); got != want {
			t.Errorf("%q; want %q", got, want)
		}
	}
}
