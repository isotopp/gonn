package proposals

import "strings"

// nameIndex finds a carried group whose name is like another one. It has a hash
// of each name in lower case. To look for a name that differs in one letter, it
// makes the hash of every such name, which takes a few steps each, whatever the
// number of carried groups. A name is compared only if its hash is there.
type nameIndex struct {
	names map[uint64]string
	// lengths are those that the names have.
	lengths map[int]struct{}
}

// hashBase makes the hash of a name: the sum of byte i times its power i. So
// the hash of a+b is that of a plus that of b times the power len(a).
const hashBase = 0x9E3779B97F4A7C15

// letters are what a name can have, in lower case (groups.ValidName).
const letters = "abcdefghijklmnopqrstuvwxyz0123456789+-_."

func newNameIndex() nameIndex {
	return nameIndex{names: map[uint64]string{}, lengths: map[int]struct{}{}}
}

// add adds a name. Of several that differ only in case, the first stays.
func (x nameIndex) add(name string) {
	lower := strings.ToLower(name)
	var hash uint64
	for i := len(lower) - 1; i >= 0; i-- {
		hash = hash*hashBase + uint64(lower[i])
	}
	if _, there := x.names[hash]; !there {
		x.names[hash] = name
		x.lengths[len(lower)] = struct{}{}
	}
}

// similar returns a name that differs only in case, or else the first in the
// alphabet that differs in one letter, or "".
func (x nameIndex) similar(name string) (found string, caseOnly bool) {
	lower := strings.ToLower(name)
	size := len(lower)
	rest := make([]uint64, size+1) // rest[i] is the hash of lower[i:].
	for i := size - 1; i >= 0; i-- {
		rest[i] = rest[i+1]*hashBase + uint64(lower[i])
	}
	if other, there := x.names[rest[0]]; there && strings.EqualFold(other, name) {
		return other, true
	}
	try := func(hash uint64) {
		if other, there := x.names[hash]; there && (found == "" || other < found) && oneLetter(lower, strings.ToLower(other)) {
			found = other
		}
	}
	_, shorter := x.lengths[size-1]
	_, same := x.lengths[size]
	_, longer := x.lengths[size+1]
	start, power := uint64(0), uint64(1) // The hash of lower[:i], and power i.
	for i := range size + 1 {
		if shorter && i < size {
			try(start + power*rest[i+1])
		}
		for _, letter := range []byte(letters) {
			if same && i < size {
				try(start + power*(uint64(letter)+hashBase*rest[i+1]))
			}
			if longer {
				try(start + power*(uint64(letter)+hashBase*rest[i]))
			}
		}
		if i < size {
			start += power * uint64(lower[i])
			power *= hashBase
		}
	}
	return found, false
}

// oneLetter reports whether one letter more, less or changed makes a out of b.
// Digits do not count: groups with numbers in their names are often a series.
func oneLetter(a, b string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	i := 0
	for i < len(a) && a[i] == b[i] {
		i++
	}
	switch {
	case i == len(b):
		return false // The same.
	case len(a) == len(b):
		return a[i+1:] == b[i+1:] && !(digit(a[i]) && digit(b[i]))
	default:
		return len(a)+1 == len(b) && a[i:] == b[i+1:] && !digit(b[i])
	}
}

func digit(c byte) bool { return c >= '0' && c <= '9' }
