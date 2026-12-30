package headerfile

import (
	"bytes"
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
		got := fmt.Sprintf("%d %d %d %v %s|%s", b.id(i), b.arrived(i), b.posted(i), b.hits([]int{i})[0].Groups, b.subject(i), b.author(i))
		if got != want {
			t.Errorf("row %d is %q; want %q", i, got, want)
		}
	}
	if b.parent(0) != HashOf("<a@x>") || b.message(0) != HashOf("<b@x>") || b.parent(1) != 0 {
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
			q.Subject = append(q.Subject, words[random.IntN(len(words))])
		}
		for range random.IntN(3) {
			q.Author = append(q.Author, words[random.IntN(len(words))])
		}
		wanted := ""
		if random.IntN(2) == 0 {
			wanted = groups[random.IntN(len(groups))]
			q.Group = func(name []byte) bool { return string(name) == wanted }
		}
		limit := 1 + random.IntN(20)

		var want []int
		for i, row := range slices.Backward(rows) {
			if matches(row, q, wanted) && len(want) < limit {
				want = append(want, i)
			}
		}
		compiled, err := q.compile()
		if err != nil {
			t.Fatal(err)
		}
		b := blockOf(t, testBlockSize, rows)
		if got := b.search(compiled, compiled.cover(), limit, nil); !slices.Equal(got, want) {
			t.Fatalf("%q %q in %q found %v; want %v", q.Subject, q.Author, wanted, got, want)
		}
	}
}

// matches says without any of the code under test, but for Fold, whether a query
// finds a row. group is the one that Query.Group covers, or empty.
func matches(row Row, q Query, group string) bool {
	has := func(text, word string) bool { return strings.Contains(Fold(text, 1000), Fold(word, 1000)) }
	for _, word := range q.Subject {
		if !has(row.Subject, word) {
			return false
		}
	}
	for _, word := range q.Author {
		if !has(row.Name, word) && !has(row.Address, word) {
			return false
		}
	}
	return (group == "" || slices.ContainsFunc(row.Groups, func(g Group) bool { return g.Name == group })) &&
		(q.From.IsZero() || !row.Posted.Before(q.From)) && (q.To.IsZero() || row.Posted.Before(q.To)) &&
		(q.Before == 0 || row.ID < q.Before) &&
		(q.MessageID == "" || row.MessageID == q.MessageID) && (q.Parent == "" || row.Parent == q.Parent)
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
	b := blockOf(t, blockSize, []Row{row})
	if len(b.subject(0)) > maxSubject || len(b.author(0)) > maxName+1+maxAddress {
		t.Errorf("%d bytes of subject, %d of author", len(b.subject(0)), len(b.author(0)))
	}
	if groups := b.hits([]int{0})[0].Groups; len(groups) != maxGroups || groups[1].Name != row.Groups[2].Name {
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
	b, err := openBlock(finish(w))
	if err != nil || b.rows != rows || rows < 50 {
		t.Fatalf("%d of %d rows, %v", b.rows, rows, err)
	}
	if last := b.id(rows - 1); last != int64(rows-1) {
		t.Errorf("the last row is %d", last)
	}
	// The writer starts again, with nothing of the last block.
	w.add(Row{ID: 5, Groups: []Group{{"other", 2}}})
	if b, err = openBlock(finish(w)); err != nil || b.rows != 1 || b.id(0) != 5 || b.hits([]int{0})[0].Groups[0].Name != "other" {
		t.Errorf("the next block has %d rows, %v", b.rows, err)
	}
}

func TestDamagedBlock(t *testing.T) {
	t.Parallel()
	w := newBlockWriter(testBlockSize)
	w.add(Row{ID: 1, Subject: "a subject"})
	good := slices.Clone(finish(w))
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

// finish returns the block of a writer, and starts a new one.
func finish(w *blockWriter) []byte {
	raw := make([]byte, w.size)
	w.encode(raw, 0)
	w.reset()
	return raw
}

func blockOf(t testing.TB, size int, rows []Row) block {
	t.Helper()
	w := newBlockWriter(size)
	for _, row := range rows {
		if !w.add(row) {
			t.Fatalf("no room for row %d", row.ID)
		}
	}
	b, err := openBlock(finish(w))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (b *block) subject(i int) []byte {
	return bytes.TrimSuffix(b.part(b.subjects, columnSubject, i), []byte{endOfText})
}

// author returns the name and the address, with endOfName between them.
func (b *block) author(i int) []byte {
	return bytes.TrimSuffix(b.part(b.authors, columnAuthor, i), []byte{endOfText})
}
