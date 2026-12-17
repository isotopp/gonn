package userdb

import (
	"cmp"
	"slices"
)

// Range is the articles of a group from First to Last, both included.
type Range struct {
	First, Last int64
}

// The functions below work on lists that are in order and whose ranges
// neither overlap nor touch. join makes such a list of any ranges.

// join returns the articles in any of the lists.
func join(lists ...[]Range) []Range {
	all := slices.Concat(lists...)
	slices.SortFunc(all, func(a, b Range) int { return cmp.Compare(a.First, b.First) })
	joined := all[:0]
	for _, r := range all {
		if end := len(joined) - 1; end >= 0 && r.First-1 <= joined[end].Last {
			joined[end].Last = max(joined[end].Last, r.Last)
		} else {
			joined = append(joined, r)
		}
	}
	return joined
}

// cut returns the articles of any ranges that lie between low and high.
func cut(ranges []Range, low, high int64) []Range {
	var inside []Range
	for _, r := range ranges {
		if r.First, r.Last = max(r.First, low), min(r.Last, high); r.First <= r.Last {
			inside = append(inside, r)
		}
	}
	return join(inside)
}

// without returns the articles of ranges that are not in removed.
func without(ranges, removed []Range) []Range {
	var left []Range
	for _, r := range ranges {
		for len(removed) > 0 && removed[0].Last < r.First {
			removed = removed[1:]
		}
		// The last one can reach into the next range, so it stays in removed.
		for _, gap := range removed {
			if gap.First > r.Last {
				break
			}
			if gap.First > r.First {
				left = append(left, Range{r.First, gap.First - 1})
			}
			r.First = gap.Last + 1
		}
		if r.First <= r.Last {
			left = append(left, r)
		}
	}
	return left
}

// contains reports whether number is in ranges.
func contains(ranges []Range, number int64) bool {
	_, found := slices.BinarySearchFunc(ranges, number, func(r Range, number int64) int {
		switch {
		case r.Last < number:
			return -1
		case r.First > number:
			return 1
		default:
			return 0
		}
	})
	return found
}
