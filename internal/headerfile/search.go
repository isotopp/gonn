package headerfile

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// readers is the number of goroutines of a search.
	readers = 4
	// datesAhead is how long before its date an article can arrive: gonn takes
	// an Injection-Date up to a day ahead, and a Date up to a day after that.
	datesAhead = 48 * time.Hour
)

// ErrEmptyWord means that nothing is left of a word of a search once it is
// folded, as of a lone accent. It would match everything.
var ErrEmptyWord = errors.New("a search word has no letters, digits or signs")

// Query says what a search finds: the articles for which all of it holds. A
// zero field asks for nothing.
type Query struct {
	// Subject and Author are words, which may have blanks in them. They match
	// also inside words, whatever the case and accents. A word of Author is in
	// the name or in the address.
	Subject, Author []string
	// Group reports whether the search covers a group. It is asked once for each
	// name in a search, and never twice at the same time. The name is only valid
	// during the call.
	Group func(name []byte) bool
	// From is the earliest date of an article, and To is after the latest.
	From, To time.Time
	// MessageID finds the article itself, and Parent the answers to it. Both
	// compare hashes. See Hit.
	MessageID, Parent string
	// Before is the history ID of the last hit of a page. The next page has the
	// hits that are older.
	Before int64
	// Limit is the most hits that are returned. 0 finds nothing.
	Limit int
}

// Hit is an article that a search found. The article may be gone by now, or be
// another one with the same hash, which somebody can make on purpose. So the
// caller looks it up, and compares HashOf with the real Message-IDs.
type Hit struct {
	ID              int64
	Message, Parent uint64 // HashOf the Message-IDs. Parent is 0 if there is none.
	Arrived, Posted time.Time
	// Groups are all groups of the article, also those that Query.Group refuses.
	Groups []Group
}

// query is a Query in the form in which blocks are searched.
type query struct {
	subject, author [][]byte
	before          int64
	message, parent uint64
	from            uint32
	to              uint64

	group func([]byte) bool
	mu    sync.Mutex
	// groups has the answers of group.
	groups map[string]bool
}

func (q *Query) compile() (*query, error) {
	c := &query{before: q.Before, to: math.MaxUint32 + 1, group: q.Group, groups: map[string]bool{}}
	for _, words := range []struct {
		from []string
		to   *[][]byte
	}{{q.Subject, &c.subject}, {q.Author, &c.author}} {
		for _, word := range words.from {
			folded := Fold(word, maxSubject)
			if folded == "" {
				return nil, ErrEmptyWord
			}
			*words.to = append(*words.to, []byte(folded))
		}
	}
	if !q.From.IsZero() {
		c.from = seconds(q.From)
	}
	if !q.To.IsZero() {
		c.to = uint64(seconds(q.To))
	}
	if q.MessageID != "" {
		c.message = HashOf(q.MessageID)
	}
	if q.Parent != "" {
		c.parent = HashOf(q.Parent)
	}
	return c, nil
}

// Matcher returns a function that reports whether the texts and the date of a
// Row match, as Search would find it, for a caller that has no file. It looks
// at no other field of the Query. The error can be ErrEmptyWord.
func (q Query) Matcher() (func(Row) bool, error) {
	c, err := q.compile()
	if err != nil {
		return nil, err
	}
	return func(row Row) bool {
		if posted := seconds(row.Posted); posted < c.from || uint64(posted) >= c.to {
			return false
		}
		subject := Fold(row.Subject, maxSubject)
		for _, word := range c.subject {
			if !strings.Contains(subject, string(word)) {
				return false
			}
		}
		if len(c.author) == 0 {
			return true
		}
		name, address := Fold(row.Name, maxName), Fold(row.Address, maxAddress)
		for _, word := range c.author {
			if !strings.Contains(name, string(word)) && !strings.Contains(address, string(word)) {
				return false
			}
		}
		return true
	}, nil
}

// cover says for one goroutine of a search which groups the search covers. It
// has its own copy of the answers, so the goroutines rarely wait for each other.
type cover struct {
	query  *query
	groups map[string]bool
	places []bool
}

// of returns which of the names of a block the search covers, by their place,
// and whether it covers any and all. They are nil if the query names no groups.
// The next call overwrites them.
func (c *cover) of(names []byte) (places []bool, any, all bool) {
	if c.query.group == nil {
		return nil, true, true
	}
	c.places, all = c.places[:0], true
	for len(names) > 0 {
		name, rest, _ := bytes.Cut(names, []byte{endOfText})
		answer, known := c.groups[string(name)]
		if !known {
			answer = c.query.covers(name)
			c.groups[string(name)] = answer
		}
		c.places, any, all, names = append(c.places, answer), any || answer, all && answer, rest
	}
	return c.places, any, all
}

// covers asks Query.Group, once for each name.
func (q *query) covers(name []byte) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	answer, known := q.groups[string(name)]
	if !known {
		answer = q.group(name)
		q.groups[string(name)] = answer
	}
	return answer
}

func (q *query) cover() *cover { return &cover{query: q, groups: map[string]bool{}} }

// hashes is a set of hashes of Message-IDs. Most that it is asked for are not
// in it, and one look at bits says so: that is much faster than the map.
type hashes struct {
	bits [1 << 10]uint64
	set  map[uint64]bool
}

func (h *hashes) add(hash uint64) {
	h.bits[hash>>6%(1<<10)] |= 1 << (hash % 64)
	h.set[hash] = true
}

func (h *hashes) has(hash uint64) bool {
	return h.bits[hash>>6%(1<<10)]&(1<<(hash%64)) != 0 && h.set[hash]
}

// view is the file as it was when a search began. Its blocks are counted from
// the oldest on, and the last one has the rows that were in memory.
type view struct {
	file     *File
	segments []*segment
	blocks   int
	// recent has the rows from memory, or is nil.
	recent *[]byte
}

func (f *File) view() (*view, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil, ErrClosed
	}
	v := &view{file: f, segments: slices.Clone(f.segments)}
	for _, s := range v.segments {
		s.users++
		v.blocks += s.blocks
	}
	if f.rows.rows() > 0 {
		v.recent = f.buffers.Get().(*[]byte)
		f.rows.encode(*v.recent, 0)
		v.blocks++
	}
	return v, nil
}

func (v *view) close() {
	if v.recent != nil {
		v.file.buffers.Put(v.recent)
	}
	v.file.release(v.segments)
}

// read reads a block. ok is false if it is damaged.
func (v *view) read(n int, raw []byte) (_ block, ok bool) {
	if v.recent != nil && n == v.blocks-1 {
		b, err := openBlock(*v.recent)
		return b, err == nil
	}
	s := v.segments[n/v.file.options.SegmentBlocks]
	n %= v.file.options.SegmentBlocks
	b, err := v.file.read(s, n, raw)
	if err != nil {
		v.file.damage(s, n, err)
	}
	return b, err == nil
}

// blocksBefore returns a number of blocks, the oldest, that hold all rows with a
// lower history ID. If blocks are damaged it can be more than are needed.
func (v *view) blocksBefore(id int64) int {
	if id == 0 {
		return v.blocks
	}
	raw := v.file.buffers.Get().(*[]byte)
	defer v.file.buffers.Put(raw)
	return sort.Search(v.blocks, func(n int) bool {
		b, ok := v.read(n, *raw)
		return ok && b.id(0) >= id
	})
}

// Search returns the articles that match, those that arrived last first. It
// reads from the newest row back, and stops when it has enough, when rows arrived
// too long before Query.From, or when ctx ends, which is an error. If a word is
// empty once folded, the error is ErrEmptyWord.
//
// To go on after a page, the caller sets Query.Before to the ID of its last hit.
// Rows that were appended meanwhile change nothing in that.
func (f *File) Search(ctx context.Context, wanted Query) ([]Hit, error) {
	q, err := wanted.compile()
	if err != nil || wanted.Limit <= 0 {
		return nil, err
	}
	v, err := f.view()
	if err != nil {
		return nil, err
	}
	defer v.close()
	var oldest uint32
	if !wanted.From.IsZero() {
		oldest = seconds(wanted.From.Add(-datesAhead))
	}

	// Each goroutine takes the next older block. All that were taken are read to
	// their end, so no hit is missed between two others.
	var next atomic.Int64
	next.Store(int64(v.blocksBefore(wanted.Before)))
	var enough atomic.Bool
	var mu sync.Mutex
	var hits []Hit
	var wait sync.WaitGroup
	for range readers {
		wait.Go(func() {
			raw := f.buffers.Get().(*[]byte)
			defer f.buffers.Put(raw)
			var rows []int
			groups := q.cover()
			for !enough.Load() && ctx.Err() == nil {
				n := next.Add(-1)
				if n < 0 {
					return
				}
				b, ok := v.read(int(n), *raw)
				if !ok {
					continue
				}
				if b.arrivedBefore(oldest) {
					enough.Store(true)
					return
				}
				if rows = b.search(q, groups, wanted.Limit, rows[:0]); len(rows) == 0 {
					continue
				}
				found := b.hits(rows)
				mu.Lock()
				hits = append(hits, found...)
				if len(hits) >= wanted.Limit {
					enough.Store(true)
				}
				mu.Unlock()
			}
		})
	}
	wait.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	slices.SortFunc(hits, func(a, b Hit) int { return cmp.Compare(b.ID, a.ID) })
	return hits[:min(len(hits), wanted.Limit)], nil
}

// Thread returns the articles with these Message-IDs and all answers below
// them, also the answers to answers, in the order of their arrival and at most
// limit of them. For the whole thread of an article, the caller names it and
// all of its References: then it does not matter if some of these are not here.
//
// It reads the file once, from the oldest row on. So it does not find an answer
// that arrived before the article it answers, unless that one is named.
func (f *File) Thread(ctx context.Context, messageIDs []string, limit int) ([]Hit, error) {
	named, thread := hashes{set: map[uint64]bool{}}, hashes{set: map[uint64]bool{}}
	for _, id := range messageIDs {
		named.add(HashOf(id))
		thread.add(HashOf(id))
	}
	v, err := f.view()
	if err != nil {
		return nil, err
	}
	defer v.close()
	var raw [readers]*[]byte
	for i := range raw {
		raw[i] = f.buffers.Get().(*[]byte)
		defer f.buffers.Put(raw[i])
	}
	var hits []Hit
	var rows []int
	// Some blocks at a time are read side by side, and looked at in order.
	for first := 0; first < v.blocks && len(hits) < limit; first += readers {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var blocks [readers]block // One that is damaged stays without rows.
		var wait sync.WaitGroup
		for i := range min(readers, v.blocks-first) {
			wait.Go(func() {
				if b, ok := v.read(first+i, *raw[i]); ok {
					blocks[i] = b
				}
			})
		}
		wait.Wait()
		for _, b := range blocks {
			rows = rows[:0]
			for i := range b.rows {
				// No hash is 0, which stands for no parent.
				if thread.has(b.parent(i)) || named.has(b.message(i)) {
					thread.add(b.message(i))
					rows = append(rows, i)
				}
			}
			hits = append(hits, b.hits(rows)...)
		}
	}
	return hits[:min(len(hits), max(limit, 0))], nil
}
