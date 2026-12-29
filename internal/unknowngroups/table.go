// Package unknowngroups counts the articles that name only groups the site does
// not carry, so that the operator can see which groups are missing.
//
// Anybody can invent names of groups, so everything here has a limit: the number
// of groups, and what is kept for each. Counting changes only the table in
// memory. Save writes what has changed, so a crash loses what came since.
//
// No name or address of an author is kept. To count the authors, the table has a
// short hash of each address, made with a random key of the site and the name of
// the group. So the hashes do not tell whether two groups have an author in
// common, and since they are short, a guessed address that fits proves little.
package unknowngroups

import (
	"cmp"
	"container/heap"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"gonn/internal/article"
	"gonn/internal/articletext"
	"gonn/internal/groups"
	"gonn/internal/metadata"
)

const (
	// MaxGroups is how many groups the table has at most.
	MaxGroups = 10_000
	// MaxAuthors is how many authors are told apart for each group. A group
	// with so many may have more.
	MaxAuthors = 16
	// maxPeers is how many peers are kept for each group.
	maxPeers = 16
	// maxOfArticle is how many groups of one article count.
	maxOfArticle = 20
	// maxName is the longest name that counts. No command of NNTP can have a
	// longer argument (RFC 3977 section 3.1).
	maxName = 497
	// maxSubject is the length of a subject in bytes, and maxRawSubject how
	// much of the header field is decoded for it.
	maxSubject    = 200
	maxRawSubject = 1000
	// quiet is how long a group stays without articles.
	quiet = 90 * 24 * time.Hour

	// A group with this many articles from this many authors is a proposal.
	proposalArticles = 3
	proposalAuthors  = 2
)

// Group is what the table tells about a group.
type Group struct {
	Name string
	// Articles counts the articles, and Approved those with an Approved header.
	Articles, Approved int64
	// Authors is how many authors were told apart, at most MaxAuthors.
	Authors int
	// First and Last are when the first and the last article came.
	First, Last time.Time
	// Peers are those that sent an article first, in the order they came.
	Peers []string
	// Subject and MessageID are those of the last article. The subject is one
	// line without control characters.
	Subject, MessageID string
	// Proposal says that enough articles of different authors named the group.
	Proposal bool
}

// Table holds the unknown groups. It can be used concurrently.
type Table struct {
	// store is nil if nothing is saved.
	store *metadata.Store
	key   []byte
	now   func() time.Time

	// saving lets one Save run at a time, and guards stored: the names that
	// have a row in the database.
	saving sync.Mutex
	stored map[string]struct{}

	// mu is held only for a moment, and never while something is written.
	mu     sync.Mutex
	groups map[string]*entry
	// order has all groups, and the one to go next on top.
	order order
	// changed says that the table is not as Save left it.
	changed bool
}

// entry is a group in the table. Its slices only grow, so a copy of the struct
// can be read without the lock.
type entry struct {
	metadata.UnknownGroup
	// at is the place in Table.order.
	at int
	// dirty says that the row in the database is older.
	dirty bool
}

func (e *entry) proposal() bool {
	return e.Articles >= proposalArticles && len(e.Authors) >= proposalAuthors
}

// Open reads the table from the store. If that fails, the table counts all the
// same but is never saved, so that it does not replace what is stored. now is
// the clock.
func Open(ctx context.Context, store *metadata.Store, now func() time.Time) (*Table, error) {
	t := &Table{store: store, now: now, stored: map[string]struct{}{}, groups: map[string]*entry{}}
	key, err := store.UnknownGroupsKey(ctx)
	var list []metadata.UnknownGroup
	if err == nil {
		list, err = store.UnknownGroups(ctx)
	}
	if err != nil {
		t.store, t.key = nil, make([]byte, 32)
		_, _ = rand.Read(t.key) // It never fails.
		return t, err
	}
	t.key = key
	for _, group := range list {
		t.stored[group.Name] = struct{}{}
		t.add(&entry{UnknownGroup: group})
	}
	return t, nil
}

// Count counts an article of a peer that names no carried group. The caller
// makes sure that it comes only once. A control message, or an article that
// replaces another, does not count.
func (t *Table) Count(parsed article.Parsed, peer string) {
	if len(parsed.Headers.Values("Control")) != 0 || len(parsed.Headers.Values("Supersedes")) != 0 {
		return
	}
	names := make([]string, 0, min(len(parsed.Newsgroups), maxOfArticle))
	for _, name := range parsed.Newsgroups {
		if len(names) == maxOfArticle {
			break
		}
		// Nobody can create a group with a reserved name.
		if len(name) <= maxName && !groups.IsReserved(name) {
			// A copy, as the name is a part of the whole header field.
			names = append(names, strings.Clone(name))
		}
	}
	if len(names) == 0 {
		return
	}
	author := address(parsed.Headers.Get("From"))
	authors := make([]uint32, len(names))
	for i, name := range names {
		authors[i] = t.hash(name, author)
	}
	approved := parsed.Approved()
	subject := OneLine(articletext.DecodeField("Subject", cut(parsed.Headers.Get("Subject"), maxRawSubject)), maxSubject)
	id := strings.Clone(parsed.MessageID)
	now := t.now()

	t.mu.Lock()
	defer t.mu.Unlock()
	t.changed = true
	for i, name := range names {
		group, known := t.groups[name]
		if !known {
			group = &entry{UnknownGroup: metadata.UnknownGroup{Name: name, First: now}}
		}
		group.dirty = true
		group.Articles++
		if approved {
			group.Approved++
		}
		if len(group.Authors) < MaxAuthors && !slices.Contains(group.Authors, authors[i]) {
			group.Authors = append(group.Authors, authors[i])
		}
		if len(group.Peers) < maxPeers && !slices.Contains(group.Peers, peer) {
			group.Peers = append(group.Peers, peer)
		}
		group.Last, group.Subject, group.MessageID = now, subject, id
		if known {
			heap.Fix(&t.order, group.at)
		} else {
			t.add(group)
		}
	}
}

// Groups returns all groups, by name.
func (t *Table) Groups() []Group {
	t.mu.Lock()
	copies := make([]metadata.UnknownGroup, 0, len(t.order))
	proposals := make(map[string]bool)
	for _, group := range t.order {
		copies = append(copies, group.UnknownGroup)
		if group.proposal() {
			proposals[group.Name] = true
		}
	}
	t.mu.Unlock()
	slices.SortFunc(copies, func(a, b metadata.UnknownGroup) int { return cmp.Compare(a.Name, b.Name) })
	list := make([]Group, len(copies))
	for i, group := range copies {
		list[i] = Group{
			Name: group.Name, Articles: group.Articles, Approved: group.Approved, Authors: len(group.Authors),
			First: group.First, Last: group.Last, Peers: slices.Clone(group.Peers),
			// Again, since it can come from the database.
			Subject: OneLine(group.Subject, maxSubject), MessageID: group.MessageID, Proposal: proposals[group.Name],
		}
	}
	return list
}

// Proposals returns the names of the groups that are proposals, in no order.
func (t *Table) Proposals() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var names []string
	for _, group := range t.order {
		if group.proposal() {
			names = append(names, group.Name)
		}
	}
	return names
}

// Remove takes groups out of the table. One that articles still name comes back.
func (t *Table) Remove(names ...string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, name := range names {
		if group, known := t.groups[name]; known {
			t.drop(group)
		}
	}
}

// RemoveMatching takes the groups out of the table for which match is true, and
// returns their number. It calls match without the lock.
func (t *Table) RemoveMatching(match func(name string) bool) int {
	t.mu.Lock()
	names := make([]string, 0, len(t.groups))
	for name := range t.groups {
		names = append(names, name)
	}
	t.mu.Unlock()
	names = slices.DeleteFunc(names, func(name string) bool { return !match(name) })
	t.Remove(names...)
	return len(names)
}

// Save removes the groups that were quiet for too long, and writes what has
// changed since the last call. What it could not write it tries again the next
// time.
func (t *Table) Save(ctx context.Context) error {
	t.saving.Lock()
	defer t.saving.Unlock()
	changed, gone := t.unsaved()
	if t.store == nil || len(changed) == 0 && len(gone) == 0 {
		return nil
	}
	if err := t.store.ChangeUnknownGroups(ctx, changed, gone); err != nil {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.changed = true
		for _, group := range changed {
			if group, known := t.groups[group.Name]; known {
				group.dirty = true
			}
		}
		return err
	}
	for _, name := range gone {
		delete(t.stored, name)
	}
	for _, group := range changed {
		t.stored[group.Name] = struct{}{}
	}
	return nil
}

// unsaved returns the groups that Save has to write, and the names of those it
// has to delete. It requires t.saving.
func (t *Table) unsaved() (changed []metadata.UnknownGroup, gone []string) {
	oldest := t.now().Add(-quiet)
	t.mu.Lock()
	defer t.mu.Unlock()
	var expired []*entry
	for _, group := range t.order {
		if group.Last.Before(oldest) {
			expired = append(expired, group)
		}
	}
	for _, group := range expired {
		t.drop(group)
	}
	if !t.changed {
		return nil, nil
	}
	t.changed = false
	for _, group := range t.order {
		if group.dirty {
			group.dirty = false
			changed = append(changed, group.UnknownGroup)
		}
	}
	for name := range t.stored {
		if _, known := t.groups[name]; !known {
			gone = append(gone, name)
		}
	}
	return changed, gone
}

// add puts a new group into the table. If that is full, the first in the order
// goes for it, unless that is a proposal. So a flood of names that each came
// twice cannot keep new groups out. It requires t.mu, but not in Open.
func (t *Table) add(group *entry) {
	if len(t.order) >= MaxGroups {
		first := t.order[0]
		if first.proposal() {
			return
		}
		t.drop(first)
	}
	t.groups[group.Name] = group
	heap.Push(&t.order, group)
}

// drop takes a group out of the table. It requires t.mu.
func (t *Table) drop(group *entry) {
	heap.Remove(&t.order, group.at)
	delete(t.groups, group.Name)
	t.changed = true
}

// hash returns the short hash of an author in a group.
func (t *Table) hash(group, author string) uint32 {
	mac := hmac.New(sha256.New, t.key)
	mac.Write([]byte(group + "\x00" + author))
	return binary.BigEndian.Uint32(mac.Sum(nil))
}

// address returns the address of the first author in a From field, in lower
// case, since people write their own in different ways.
func address(from string) string {
	if list, err := articletext.ParseRawAddresses(from); err == nil && len(list) > 0 {
		from = list[0].Address
	}
	return strings.ToLower(from)
}

func cut(text string, size int) []byte {
	return []byte(text[:min(len(text), size)])
}

// OneLine returns text of a stranger as one line that is safe to show on a
// terminal, with at most size bytes.
func OneLine(text string, size int) string {
	var clean strings.Builder
	for _, r := range text { // A broken character comes as U+FFFD.
		switch {
		case unicode.IsSpace(r), r == '\u2028', r == '\u2029':
			r = ' '
		case unicode.IsControl(r), unicode.Is(unicode.Bidi_Control, r):
			continue
		}
		if clean.Len()+utf8.RuneLen(r) > size {
			break
		}
		clean.WriteRune(r)
	}
	return strings.TrimSpace(clean.String())
}

// order is a heap of the groups. Those that are no proposals come first, and of
// them those with the fewest articles, and then those quiet for longest. With a
// heap, a flood of invented names costs little even if the table is full.
type order []*entry

func (o order) Len() int { return len(o) }

func (o order) Less(i, j int) bool {
	a, b := o[i], o[j]
	if a.proposal() != b.proposal() {
		return b.proposal()
	}
	if a.Articles != b.Articles {
		return a.Articles < b.Articles
	}
	return a.Last.Before(b.Last)
}

func (o order) Swap(i, j int) {
	o[i], o[j] = o[j], o[i]
	o[i].at, o[j].at = i, j
}

func (o *order) Push(x any) {
	group := x.(*entry)
	group.at = len(*o)
	*o = append(*o, group)
}

func (o *order) Pop() any {
	old := *o
	last := len(old) - 1
	group := old[last]
	old[last] = nil
	*o = old[:last]
	return group
}
