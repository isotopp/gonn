package spamfilter

import (
	"encoding/binary"
	"math"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// MaxKeys is how many keys the table of a check has at most.
	MaxKeys = 100_000
	// ways is how many keys a set has.
	ways = 16
	sets = MaxKeys / ways
	// maxRuns is how many runs of a key are told apart.
	maxRuns = 3
	// keepRuns is how long a key that is counted by dates stays after its last
	// article came. A backlog may still bring more of its run.
	keepRuns = 24 * time.Hour
)

// key is a keyed hash of what a check compares.
type key [16]byte

// table counts the articles of each key. Its memory is fixed: a key belongs in
// one of the sets, which has places for a few keys and a lock of its own. So
// adding a key takes the same time however full the table is, and goroutines
// seldom wait for each other. Since the hashes are keyed, nobody can choose the
// set of a key.
//
// If a set is full, a new key takes the place of the one with the lowest count,
// and of these the one that was quiet for longest. A key that was quiet for the
// time after which its count starts again goes before all others. So a flood of
// invented keys, which come once each, replaces its own keys and not those of a
// flood that repeats.
type table struct {
	// quiet is the time in milliseconds after which a count starts again.
	quiet int64
	// keep is how long a key stays after its last article came.
	keep          time.Duration
	sets          []set
	keys, evicted atomic.Int64
}

type set struct {
	mu sync.Mutex
	// changed says that the stored set is older.
	changed bool
	places  [ways]place
}

// place is a place for a key. It is free if it has no run. All times are in Unix
// milliseconds.
type place struct {
	key key
	// runs are in no order. One with the count 0 is none.
	runs [maxRuns]run
	// seen is when the last article came.
	seen int64
}

// run is a row of articles with one key, none of which is further from the next
// than the quiet time. The date of an article says to which run it belongs.
type run struct {
	first, last int64
	count       int64
}

func newTable(quiet, keep time.Duration) *table {
	return &table{quiet: quiet.Milliseconds(), keep: keep, sets: make([]set, sets)}
}

func (t *table) setOf(k key) *set {
	return &t.sets[binary.BigEndian.Uint64(k[:])%sets]
}

// add counts an article with the key k and this date, which came at arrived, and
// returns the count of its run, and the last date in it before, for undo.
func (t *table) add(k key, date, arrived time.Time) (count int, before int64) {
	now := arrived.UnixMilli()
	s := t.setOf(k)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changed = true
	p := s.find(k)
	if p == nil {
		p = s.worst(now, t.quiet)
		switch {
		case p.free():
			t.keys.Add(1)
		case p.worth(now, t.quiet) > 0:
			t.evicted.Add(1)
		}
		*p = place{key: k, seen: now}
	}
	p.seen = max(p.seen, now)
	counted, before := p.add(date.UnixMilli(), t.quiet)
	return int(min(counted, math.MaxInt32)), before
}

// next returns the count that add would return, and changes nothing.
func (t *table) next(k key, date time.Time) int {
	s := t.setOf(k)
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.find(k)
	if p == nil {
		return 1
	}
	added := *p
	count, _ := added.add(date.UnixMilli(), t.quiet)
	return int(min(count, math.MaxInt32))
}

// undo takes back an add with the same key and date, which returned count and
// before. If no other article came since, the run ends where it did, so that an
// article that is taken back each time does not keep a count from running out. If
// the key has lost its place meanwhile, there is nothing to take back.
func (t *table) undo(k key, date time.Time, count int, before int64) {
	s := t.setOf(k)
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.find(k)
	if p == nil {
		return
	}
	s.changed = true
	at := date.UnixMilli()
	for i := range p.runs {
		if r := &p.runs[i]; r.count > 0 && r.first <= at && at <= r.last {
			if r.count == int64(count) && r.last == at {
				r.last = before
			}
			if r.count--; r.count == 0 {
				*r = run{}
			}
			break
		}
	}
	if p.free() {
		t.keys.Add(-1)
	}
}

// find returns the place of a key, or nil. It requires the lock.
func (s *set) find(k key) *place {
	for i := range s.places {
		if p := &s.places[i]; p.key == k && !p.free() {
			return p
		}
	}
	return nil
}

// worst returns the place that a new key gets. It requires the lock.
func (s *set) worst(now, quiet int64) *place {
	worst := &s.places[0]
	for i := range s.places {
		p := &s.places[i]
		if p.free() {
			return p
		}
		a, b := p.worth(now, quiet), worst.worth(now, quiet)
		if a < b || a == b && p.seen < worst.seen {
			worst = p
		}
	}
	return worst
}

func (p *place) free() bool { return p.highest() == 0 }

// highest returns the highest count of the runs.
func (p *place) highest() int64 {
	return max(p.runs[0].count, p.runs[1].count, p.runs[2].count)
}

// worth is the count that is lost if the key goes: 0 if it was quiet for so long
// that the count starts again.
func (p *place) worth(now, quiet int64) int64 {
	if now-p.seen > quiet {
		return 0
	}
	return p.highest()
}

// add counts an article in the run to which its date belongs, or begins a new
// one, and returns the count, and the last date of the run before. An article can
// close the gap between two runs. If there are too many runs, the one with the
// lowest count goes, and of these the oldest.
func (p *place) add(date, quiet int64) (count, before int64) {
	for i := range p.runs {
		r := &p.runs[i]
		if r.count == 0 || date < r.first-quiet || date > r.last+quiet {
			continue
		}
		before = r.last
		r.count++
		r.first, r.last = min(r.first, date), max(r.last, date)
		for j := range p.runs {
			other := &p.runs[j]
			if j == i || other.count == 0 || other.last < r.first-quiet || other.first > r.last+quiet {
				continue
			}
			r.count += other.count
			r.first, r.last = min(r.first, other.first), max(r.last, other.last)
			*other = run{}
		}
		return r.count, before
	}
	worst := &p.runs[0]
	for i := range p.runs {
		r := &p.runs[i]
		if r.count < worst.count || r.count == worst.count && r.last < worst.last {
			worst = r
		}
	}
	*worst = run{first: date, last: date, count: 1}
	return 1, date
}

// placeSize is the size of a stored place: the key, the time seen, and the runs.
const placeSize = 16 + 8 + maxRuns*3*8

// unsaved removes the keys whose last article came too long ago, and returns the
// sets that have changed since the last call, by number. A set without keys is
// empty. It holds the lock of one set at a time.
func (t *table) unsaved(now time.Time) map[int][]byte {
	changed := map[int][]byte{}
	oldest := now.Add(-t.keep).UnixMilli()
	for i := range t.sets {
		if stored, ok := t.unsavedSet(&t.sets[i], oldest); ok {
			changed[i] = stored
		}
	}
	return changed
}

func (t *table) unsavedSet(s *set, oldest int64) (stored []byte, changed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.places {
		if p := &s.places[i]; !p.free() && p.seen < oldest {
			*p = place{}
			t.keys.Add(-1)
			s.changed = true
		}
	}
	if !s.changed {
		return nil, false
	}
	s.changed = false
	for i := range s.places {
		p := &s.places[i]
		if p.free() {
			continue
		}
		stored = append(stored, p.key[:]...)
		stored = binary.BigEndian.AppendUint64(stored, uint64(p.seen))
		for _, r := range p.runs {
			for _, value := range []int64{r.first, r.last, r.count} {
				stored = binary.BigEndian.AppendUint64(stored, uint64(value))
			}
		}
	}
	return stored, true
}

// notSaved says that the changed sets were not written after all.
func (t *table) notSaved(changed map[int][]byte) {
	for i := range changed {
		s := &t.sets[i]
		s.mu.Lock()
		s.changed = true
		s.mu.Unlock()
	}
}

// load reads the keys of a stored set into the table.
func (t *table) load(stored []byte, now time.Time) {
	for ; len(stored) >= placeSize; stored = stored[placeSize:] {
		var p place
		rest := stored[copy(p.key[:], stored):]
		next := func() int64 {
			value := int64(binary.BigEndian.Uint64(rest))
			rest = rest[8:]
			return value
		}
		// The clock may have been wrong. A time in the future would keep the key.
		p.seen = min(next(), now.UnixMilli())
		for i := range p.runs {
			p.runs[i] = run{first: next(), last: next(), count: next()}
		}
		s := t.setOf(p.key)
		s.mu.Lock()
		if place := s.worst(p.seen, t.quiet); place.free() && !p.free() {
			*place = p
			t.keys.Add(1)
		}
		s.mu.Unlock()
	}
}
