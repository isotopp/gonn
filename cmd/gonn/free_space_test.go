package main

import (
	"strings"
	"testing"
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
		for _, space := range c.tooLow([]filesystemSpace{{1, "a", step.first}, {2, "b", step.second}}) {
			low = append(low, space.dir)
		}
		if got := strings.Join(low, " "); got != step.low {
			t.Errorf("step %d: %q has too little; want %q", i, got, step.low)
		}
	}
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
		if got := c.describe([]filesystemSpace{{1, "/srv", free}}, true); got != want {
			t.Errorf("%q; want %q", got, want)
		}
	}
}
