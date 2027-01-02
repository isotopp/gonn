package peerqueue_test

import (
	"cmp"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/peerqueue"
	"github.com/isotopp/gonn/internal/spool"
)

// TestRandomSeries compares long random series of calls with a simple model. It
// logs its seed. GONN_QUEUE_SEED repeats a run, GONN_QUEUE_STEPS sets its length.
func TestRandomSeries(t *testing.T) {
	number := func(name string, otherwise int) int {
		if n, err := strconv.Atoi(os.Getenv(name)); err == nil {
			return n
		}
		return otherwise
	}
	seed := number("GONN_QUEUE_SEED", int(time.Now().UnixNano()))
	steps := number("GONN_QUEUE_STEPS", 1500)
	t.Logf("GONN_QUEUE_SEED=%d GONN_QUEUE_STEPS=%d", seed, steps)
	t.Run("ended by Close", func(t *testing.T) { randomSeries(t, uint64(seed), steps, false) })
	t.Run("killed", func(t *testing.T) { randomSeries(t, uint64(seed), steps, true) })
}

// modelEntry is what the model knows of an entry that is not settled.
type modelEntry struct {
	entry   peerqueue.Entry
	segment string // The name of its file.
	taken   bool
	due     time.Time
}

type model struct {
	t    *testing.T
	dir  string
	q    *peerqueue.Queue
	full diskFull
	now  time.Time
	// entries are in the order they were appended.
	entries []*modelEntry
	// unsaved has what was settled since the last sync: it may come back after a
	// crash.
	unsaved []*modelEntry
	// queued has when the newest entry of each segment was queued, settled or not.
	queued map[string]time.Time
}

const modelDeferred = 5

func randomSeries(t *testing.T, seed uint64, steps int, killed bool) {
	random := rand.New(rand.NewPCG(seed, 0))
	m := &model{t: t, dir: filepath.Join(t.TempDir(), "peer"), now: start, queued: map[string]time.Time{}}
	m.open()
	for step := range steps {
		m.now = m.now.Add(time.Duration(random.IntN(60)) * time.Second)
		what := m.step(random, step, killed)
		if t.Failed() {
			t.Fatalf("step %d, %s", step, what)
		}
	}
}

func (m *model) step(random *rand.Rand, step int, killed bool) string {
	some := func() []*modelEntry { // Some of those that are taken.
		return filter(m.entries, func(e *modelEntry) bool { return e.taken && random.IntN(3) > 0 })
	}
	switch n := random.IntN(100); {
	case n < 35:
		// Now and then the clock goes back, also by hours.
		if random.IntN(50) == 0 {
			m.now = m.now.Add(-time.Duration(random.IntN(120)) * time.Minute)
		}
		m.append(fmt.Sprint(step), m.now.Add(-time.Duration(random.IntN(90))*time.Second))
		return "Append"
	case n < 55:
		m.take(m.now.Add(-time.Duration(60+random.IntN(60))*time.Minute), 1+random.IntN(8))
		return "Take"
	case n < 70:
		entries := some()
		m.q.Settle(queueEntries(entries))
		m.settled(entries, true)
		m.check()
		return "Settle"
	case n < 76:
		entries, until := some(), m.now.Add(time.Duration(random.IntN(300))*time.Second)
		for _, e := range entries {
			e.entry.Alone = random.IntN(3) == 0
			e.taken, e.due = false, until
		}
		m.q.Defer(queueEntries(entries), until)
		m.check()
		return "Defer"
	case n < 84:
		entries := some()
		m.q.Release(queueEntries(entries))
		for _, e := range entries {
			e.taken = false
		}
		m.check()
		return "Release"
	case n < 88:
		m.expire(m.now.Add(-time.Duration(random.IntN(60))*time.Minute), int64(random.IntN(step+1)))
		return "Expire"
	case n < 89:
		m.purge(filter(some(), func(*modelEntry) bool { return random.IntN(4) == 0 }))
		return "Purge"
	case n < 95:
		if err := m.q.Sync(); err != nil {
			m.t.Error(err)
		}
		if !m.full {
			m.unsaved = nil
		}
		return "Sync"
	case n < 97:
		m.full = !m.full
		return "a full disk, or space again"
	default:
		if !killed {
			if err := m.q.Close(); err != nil {
				m.t.Error(err)
			}
			if !m.full {
				m.unsaved = nil
			}
		}
		m.open()
		return "Open"
	}
}

func filter(entries []*modelEntry, keep func(*modelEntry) bool) []*modelEntry {
	return slices.DeleteFunc(slices.Clone(entries), func(e *modelEntry) bool { return !keep(e) })
}

func queueEntries(entries []*modelEntry) []peerqueue.Entry {
	var list []peerqueue.Entry
	for _, e := range entries {
		list = append(list, e.entry)
	}
	return list
}

// settled removes entries from the model. They may come back after a crash if
// nothing has saved that they are settled.
func (m *model) settled(entries []*modelEntry, unsaved bool) {
	m.entries = filter(m.entries, func(e *modelEntry) bool { return !slices.Contains(entries, e) })
	if unsaved {
		m.unsaved = append(m.unsaved, entries...)
	}
}

// inOrder returns the entries that can be offered, in their order.
func (m *model) inOrder() []*modelEntry {
	deferred := filter(m.entries, func(e *modelEntry) bool { return !e.due.IsZero() })
	others := filter(m.entries, func(e *modelEntry) bool { return e.due.IsZero() && !e.taken })
	slices.SortStableFunc(others, func(a, b *modelEntry) int { return cmp.Compare(b.segment, a.segment) })
	if len(deferred) >= modelDeferred {
		others = nil
	}
	due := filter(deferred, func(e *modelEntry) bool { return !e.taken && !e.due.After(m.now) })
	slices.SortStableFunc(due, func(a, b *modelEntry) int { return a.due.Compare(b.due) })
	return append(others, due...)
}

// check compares the counter, and the segments that there are.
func (m *model) check() {
	m.t.Helper()
	if n := m.q.Waiting(time.Time{}); n != len(m.entries) {
		m.t.Errorf("%d entries wait; want %d", n, len(m.entries))
	}
	window := m.now.Add(-30 * time.Minute)
	recent := filter(m.entries, func(e *modelEntry) bool { return m.queued[e.segment].After(window) })
	if n := m.q.Waiting(window); n != len(recent) {
		m.t.Errorf("%d entries wait in segments within the window; want %d", n, len(recent))
	}
	segments, err := filepath.Glob(filepath.Join(m.dir, "*.segment"))
	if err != nil {
		m.t.Fatal(err)
	}
	// After the clock went back, a new one can get the name of one that is gone.
	maps.DeleteFunc(m.queued, func(segment string, _ time.Time) bool { return !slices.Contains(segments, segment) })
	used := map[string]bool{}
	for _, e := range m.entries {
		used[e.segment] = true
	}
	for i, segment := range segments {
		if !used[segment] && i < len(segments)-1 {
			m.t.Errorf("%s is settled and still there", segment)
		}
		delete(used, segment)
	}
	if len(used) > 0 {
		m.t.Errorf("gone with entries that wait: %v", used)
	}
}

func (m *model) open() {
	m.q = open(m.t, m.dir, peerqueue.Options{
		SegmentSize: 600, SegmentAge: 20 * time.Minute, MaxDeferred: modelDeferred, Write: m.full.write,
	})
	// Taken and deferred entries wait again, and what was not saved may.
	entries := append(slices.Clone(m.unsaved), m.entries...)
	slices.SortFunc(entries, func(a, b *modelEntry) int { return cmp.Compare(a.entry.Sequence, b.entry.Sequence) })
	there := map[string]bool{}
	for _, e := range read(m.t, m.dir) {
		there[e.MessageID] = true
	}
	for _, e := range m.entries {
		if !there[e.entry.MessageID] {
			m.t.Errorf("%s is lost", e.entry.MessageID)
		}
	}
	m.entries = filter(entries, func(e *modelEntry) bool { return there[e.entry.MessageID] })
	m.unsaved = filter(entries, func(e *modelEntry) bool { return !there[e.entry.MessageID] })
	for _, e := range m.entries {
		e.taken, e.due = false, time.Time{}
		e.entry.Alone = false
	}
	if len(there) != len(m.entries) {
		m.t.Errorf("%d entries are back; want %d", len(there), len(m.entries))
	}
	m.check()
}

func (m *model) append(name string, at time.Time) {
	e := entry(name, 0)
	e.QueuedAt = at
	e.Token.Position, _ = strconv.ParseInt(name, 10, 64)
	if err := m.q.Append(e); (err != nil) != bool(m.full) {
		m.t.Errorf("Append = %v", err)
	}
	if !m.full {
		all := read(m.t, m.dir)
		i := slices.IndexFunc(all, func(other peerqueue.Entry) bool { return other.MessageID == e.MessageID })
		if i < 0 {
			m.t.Fatalf("%s cannot be read", e.MessageID)
		}
		e.Sequence = all[i].Sequence
		if n := len(m.entries); n > 0 && e.Sequence <= m.entries[n-1].entry.Sequence {
			m.t.Errorf("the sequence %d follows %d", e.Sequence, m.entries[n-1].entry.Sequence)
		}
		segment := newest(m.t, m.dir)
		m.entries = append(m.entries, &modelEntry{entry: e, segment: segment})
		if at.After(m.queued[segment]) {
			m.queued[segment] = at
		}
	}
	m.check()
}

func (m *model) take(cutoff time.Time, limit int) {
	entries, err := m.q.Take(m.now, cutoff, limit)
	if err != nil {
		m.t.Error(err)
	}
	var expected, old []*modelEntry
	for _, e := range m.inOrder() {
		alone := e.entry.Alone && !e.due.IsZero()
		if len(expected) == limit || alone && len(expected) > 0 {
			break
		}
		if !e.entry.QueuedAt.After(cutoff) {
			old = append(old, e)
			continue
		}
		expected = append(expected, e)
		if alone {
			break
		}
	}
	m.settled(old, true)
	if len(entries) != len(expected) {
		m.t.Fatalf("Take returned %d entries; want %d", len(entries), len(expected))
	}
	for i, e := range expected {
		if entries[i].MessageID != e.entry.MessageID || entries[i].Sequence != e.entry.Sequence {
			m.t.Errorf("entry %d is %s; want %s", i, entries[i].MessageID, e.entry.MessageID)
		}
		e.entry, e.taken = entries[i], true
	}
	m.check()
}

func (m *model) expire(cutoff time.Time, overwritten int64) {
	gone := func(token spool.Token) bool { return token.Position < overwritten }
	stay := map[string]bool{}
	for _, e := range m.entries {
		if e.taken || e.entry.QueuedAt.After(cutoff) && !gone(e.entry.Token) {
			stay[e.segment] = true
		}
	}
	expired := filter(m.entries, func(e *modelEntry) bool { return !stay[e.segment] })
	if n, err := m.q.Expire(cutoff, gone); n != len(expired) || err != nil {
		m.t.Errorf("Expire = %d, %v; want %d", n, err, len(expired))
	}
	m.settled(expired, false)
	m.check()
}

func (m *model) purge(inTransfer []*modelEntry) {
	var sequences []int64
	kept := map[string]bool{}
	for _, e := range inTransfer {
		sequences = append(sequences, e.entry.Sequence)
		kept[e.segment] = true
	}
	purged := filter(m.entries, func(e *modelEntry) bool { return !slices.Contains(inTransfer, e) })
	if n, err := m.q.Purge(sequences); n != len(purged) || err != nil {
		m.t.Errorf("Purge = %d, %v; want %d", n, err, len(purged))
	}
	// On a full disk only deleting a segment makes sure of it.
	m.settled(filter(purged, func(e *modelEntry) bool { return !kept[e.segment] }), false)
	m.settled(filter(purged, func(e *modelEntry) bool { return kept[e.segment] }), bool(m.full))
	m.check()
}
