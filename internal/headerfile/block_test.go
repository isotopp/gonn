package headerfile

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

// testBlockSize makes blocks of a few dozen rows.
const testBlockSize = 8 << 10

func TestBlockKeepsRows(t *testing.T) {
	t.Parallel()
	rows := []Row{
		{
			ID: 7, Arrived: time.Unix(1_800_000_100, 0), Posted: time.Unix(1_800_000_000, 0),
			Groups:    []Group{{"de.test", 12}, {"alt.test", 1 << 40}},
			MessageID: "<b@x>", Parent: "<a@x>", Subject: "Re: Grüße", Name: "Jürgen Müller", Address: "JM@example.net",
		},
		{ID: 1 << 40, Arrived: time.Unix(-5, 0), Posted: time.Unix(1<<40, 0), Groups: []Group{{"alt.test", 3}}, MessageID: "<c@x>"},
	}
	b := blockOf(t, testBlockSize, rows)
	if b.rows != len(rows) {
		t.Fatalf("%d rows", b.rows)
	}
	for i, want := range []string{
		"7 1800000100 1800000000 [{de.test 12} {alt.test 1099511627776}] re: grusse|jurgen muller\x01jm@example.net",
		"1099511627776 0 4294967295 [{alt.test 3}] |\x01",
	} {
		got := fmt.Sprintf("%d %d %d %v %s|%s", b.id(i), b.arrived(i), b.posted(i), b.groups(i), b.subject(i), b.author(i))
		if got != want {
			t.Errorf("row %d is %q; want %q", i, got, want)
		}
	}
	if b.parent(0) != hashOf("<a@x>") || b.message(0) != hashOf("<b@x>") || b.parent(1) != 0 {
		t.Errorf("hashes %x %x %x", b.parent(0), b.message(0), b.parent(1))
	}
}

func TestBlockSearch(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(1, 1))
	words := []string{"a", "ab", "b", "ba", "Übung", "x"}
	text := func() string {
		var out []string
		for range random.IntN(4) {
			out = append(out, words[random.IntN(len(words))])
		}
		return strings.Join(out, " ")
	}
	groups := []string{"a", "a.b", "b", "c"}
	for range 300 {
		var rows []Row
		for i := range random.IntN(60) {
			row := Row{ID: int64(i), Subject: text(), Name: text(), Address: text()}
			for _, g := range random.Perm(3)[:1+random.IntN(2)] {
				row.Groups = append(row.Groups, Group{groups[g], random.Int64N(1000)})
			}
			rows = append(rows, row)
		}
		var q Query
		for range random.IntN(3) {
			q.Subject = append(q.Subject, Fold(words[random.IntN(len(words))], 100))
		}
		for range random.IntN(3) {
			q.Author = append(q.Author, Fold(words[random.IntN(len(words))], 100))
		}
		wanted := ""
		if random.IntN(2) == 0 {
			wanted = groups[random.IntN(len(groups))]
			q.Group = func(name []byte) bool { return string(name) == wanted }
		}
		limit := 1 + random.IntN(20)

		var want []int
		for i, row := range slices.Backward(rows) {
			matches := wanted == "" || slices.ContainsFunc(row.Groups, func(g Group) bool { return g.Name == wanted })
			for _, word := range q.Subject {
				matches = matches && strings.Contains(Fold(row.Subject, 1000), word)
			}
			for _, word := range q.Author {
				matches = matches && (strings.Contains(Fold(row.Name, 1000), word) || strings.Contains(Fold(row.Address, 1000), word))
			}
			if matches && len(want) < limit {
				want = append(want, i)
			}
		}
		b := blockOf(t, testBlockSize, rows)
		if got := b.search(&q, limit, nil); !slices.Equal(got, want) {
			t.Fatalf("%q %q in %q found %v; want %v", q.Subject, q.Author, wanted, got, want)
		}
	}
}

// A hostile article gets a row too, and one that has room in every block.
func TestBlockLimitsARow(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("ä long header ", 20_000)
	row := Row{ID: 1, MessageID: "<a@x>", Subject: long, Name: long, Address: long}
	for i := range 5000 {
		row.Groups = append(row.Groups, Group{fmt.Sprintf("alt.%d.%s", i, strings.Repeat("x", maxGroupName-9)), 1 << 62})
	}
	row.Groups[1].Name = strings.Repeat("y", maxGroupName+1)
	b := blockOf(t, BlockSize, []Row{row})
	if len(b.subject(0)) > maxSubject || len(b.author(0)) > maxName+1+maxAddress {
		t.Errorf("%d bytes of subject, %d of author", len(b.subject(0)), len(b.author(0)))
	}
	if groups := b.groups(0); len(groups) != maxGroups || groups[1].Name != row.Groups[2].Name {
		t.Errorf("%d groups, the second is %.20q", len(groups), groups[1].Name)
	}
}

func TestBlockIsFull(t *testing.T) {
	t.Parallel()
	w := newBlockWriter(testBlockSize)
	rows := 0
	for w.add(Row{ID: int64(rows), Groups: []Group{{fmt.Sprintf("group.%d", rows%7), 1}}, Subject: strings.Repeat("s", rows%50)}) {
		rows++
	}
	b, err := openBlock(w.finish())
	if err != nil || b.rows != rows || rows < 50 {
		t.Fatalf("%d of %d rows, %v", b.rows, rows, err)
	}
	if last := b.id(rows - 1); last != int64(rows-1) {
		t.Errorf("the last row is %d", last)
	}
	// The writer starts again, with nothing of the last block.
	w.add(Row{ID: 5, Groups: []Group{{"other", 2}}})
	if b, err = openBlock(w.finish()); err != nil || b.rows != 1 || b.id(0) != 5 || b.groups(0)[0].Name != "other" {
		t.Errorf("the next block has %d rows, %v", b.rows, err)
	}
}

func TestDamagedBlock(t *testing.T) {
	t.Parallel()
	w := newBlockWriter(testBlockSize)
	w.add(Row{ID: 1, Subject: "a subject"})
	good := slices.Clone(w.finish())
	for i := 0; i < len(good); i++ {
		damaged := slices.Clone(good)
		damaged[i] ^= 0x10
		if _, err := openBlock(damaged); err == nil {
			t.Fatalf("a block with byte %d changed is not reported", i)
		}
	}
	for _, block := range [][]byte{nil, good[:10], good[:len(good)-1], make([]byte, testBlockSize)} {
		if _, err := openBlock(block); err == nil {
			t.Errorf("a block of %d bytes is not reported", len(block))
		}
	}
}

func blockOf(t testing.TB, size int, rows []Row) block {
	t.Helper()
	w := newBlockWriter(size)
	for _, row := range rows {
		if !w.add(row) {
			t.Fatalf("no room for row %d", row.ID)
		}
	}
	b, err := openBlock(w.finish())
	if err != nil {
		t.Fatal(err)
	}
	return b
}
