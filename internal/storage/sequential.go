package storage

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/spool"
)

var (
	errMetabufUnavailable = errors.New("article storage destination is unavailable")
	ErrMemberRetired      = errors.New("article storage destination was retired")
	ErrStaleStorage       = errors.New("article storage changed while the article was filed")
	errBufferShut         = errors.New("the buffer is being drained or retired")
)

// metabufRotation writes each metabuf sequentially: every article goes to
// the metabuf's current member. A member's turn starts at its write
// position and ends one data capacity later. When the next record would
// pass the turn end, the next active member in list order becomes current
// first. A turn therefore never overwrites its own records: each member
// overwrites only its previous contents, oldest first. The current member
// and its turn end are kept in the article store and written before the
// first article goes to a new current member.
//
// Each metabuf has its own turn lock, metabufTurn.mu, held from choosing
// the member until the article's spool append is done, so concurrent
// filings never write past the end of a turn. Appends to one cycbuff are
// serialized by its spool writer lock anyway.
//
// Lock order: the Manager's lock (Manager.mu), turn lock, spool writer.
// Filings start at the turn lock and never take the Manager's lock. Storage
// changes hold the Manager's lock and take turn locks under it: placeAdded and
// forget during a sync, and leave when retire ends a retired member's turn.
// A filing that finds a buffer's gate shut gives up the turn lock before it
// waits, because whoever shut the gate may need that lock. metabufRotation.mu
// only guards the turns map and is never held while taking another lock. The
// package documentation gives the whole order, with the daemon's mutex above
// it.
type metabufRotation struct {
	history ArticleStore
	mu      sync.Mutex // guards turns
	turns   map[string]*metabufTurn
}

// metabufTurn is the in-memory turn of one metabuf. Its fields are read and
// written only under its own mu, the metabuf's turn lock, not under
// metabufRotation.mu. Until loaded, the recorded turn has not been read.
// A member added by a sync is current only in snapshots of that sync's
// generation or later.
type metabufTurn struct {
	mu         sync.Mutex
	loaded     bool
	member     string
	end        int64
	generation uint64
	// written is the size of all records since the start of gonn. It never falls, also
	// not when the metabuf is removed and made again, and is read without mu.
	written atomic.Int64
}

func newMetabufRotation(history ArticleStore) *metabufRotation {
	return &metabufRotation{history: history, turns: make(map[string]*metabufTurn)}
}

func (r *metabufRotation) turn(metabuf string) *metabufTurn {
	r.mu.Lock()
	defer r.mu.Unlock()
	turn := r.turns[metabuf]
	if turn == nil {
		turn = &metabufTurn{}
		r.turns[metabuf] = turn
	}
	return turn
}

// Store appends an article to the current member of metabuf, as the
// rotation chooses it with the membership and retirement published in
// snapshot. It returns the token and the release of the member's buffer
// gate, which the caller holds until the article's metadata is filed. A
// spool.ErrRecordDoesNotFit error means the article cannot be stored in
// the current member. ErrStaleStorage means a sync has made a member
// current that snapshot predates, and ErrMemberRetired that the chosen
// member was retired after snapshot was taken; in both cases the caller
// retries with the published snapshot (Active). Store takes the metabuf's
// turn lock and never the Manager's lock.
func (m *Manager) Store(ctx context.Context, snapshot Snapshot, metabuf string, raw []byte, protected spool.Token) (spool.Token, func(), error) {
	return m.rotation.store(ctx, snapshot, metabuf, raw, protected)
}

// TryStore is Store for an article that nobody waits for: while a drain or a
// retirement keeps articles out of the buffer, it fails at once.
func (m *Manager) TryStore(ctx context.Context, snapshot Snapshot, metabuf string, raw []byte, protected spool.Token) (spool.Token, func(), error) {
	token, release, opened, err := m.rotation.tryStore(ctx, snapshot, metabuf, raw, protected)
	if opened != nil {
		return spool.Token{}, nil, errBufferShut
	}
	return token, release, err
}

// store appends an article to the current member of metabuf, with the
// membership and retirement published in storage. It returns the token and
// the release of the member's buffer gate, which the caller holds until the
// article's metadata is filed. A spool.ErrRecordDoesNotFit error means the
// article cannot be stored in the current member. ErrStaleStorage means a
// sync has made a member current that storage predates, and ErrMemberRetired
// that the chosen member was retired after storage was taken; in both cases
// the caller retries with the published snapshot.
func (r *metabufRotation) store(ctx context.Context, storage Snapshot, metabuf string, raw []byte, protected spool.Token) (spool.Token, func(), error) {
	for {
		token, release, opened, err := r.tryStore(ctx, storage, metabuf, raw, protected)
		if opened == nil {
			return token, release, err
		}
		select {
		case <-opened:
		case <-ctx.Done():
			return spool.Token{}, nil, ctx.Err()
		}
	}
}

// tryStore is store, except that it does not wait for the gate of the current
// member. If the gate is shut, it returns a channel that is closed when it
// opens.
func (r *metabufRotation) tryStore(ctx context.Context, storage Snapshot, metabuf string, raw []byte, protected spool.Token) (spool.Token, func(), <-chan struct{}, error) {
	turn := r.turn(metabuf)
	turn.mu.Lock()
	defer turn.mu.Unlock()
	buffer, err := r.current(ctx, turn, storage, metabuf, len(raw))
	if err != nil {
		return spool.Token{}, nil, nil, err
	}
	release, opened, err := buffer.beginWrite()
	if release == nil {
		return spool.Token{}, nil, opened, err
	}
	token, err := buffer.StorePreserving(raw, protected)
	if err != nil {
		release()
		return spool.Token{}, nil, nil, err
	}
	turn.written.Add(spool.RecordSize(len(raw)))
	return token, release, nil, nil
}

// current returns the member an article of length bytes goes to, after
// switching to the next member if the article's record would pass the end of
// the current turn, or the current member has left the rotation. An article
// too large for the current member never switches; the spool refuses it. It
// requires turn.mu.
func (r *metabufRotation) current(ctx context.Context, turn *metabufTurn, storage Snapshot, metabuf string, length int) (*Buffer, error) {
	if storage.generation < turn.generation {
		return nil, ErrStaleStorage
	}
	members := storage.activeMembers(metabuf)
	if len(members) == 0 {
		return nil, errMetabufUnavailable
	}
	if !turn.loaded {
		if err := r.load(ctx, turn, storage, metabuf, members); err != nil {
			return nil, err
		}
	}
	buffer := storage.Buffers[turn.member]
	if !slices.Contains(members, turn.member) ||
		buffer.Fits(length) && buffer.End()+spool.RecordSize(length) > turn.end {
		next := storage.memberAfter(metabuf, members, turn.member)
		if err := r.switchTo(ctx, turn, metabuf, next, storage.Buffers[next]); err != nil {
			return nil, err
		}
	}
	return storage.Buffers[turn.member], nil
}

// load adopts the recorded turn when recoveredMember finds it usable, and
// otherwise starts a new turn in the member recoveredMember names. A member
// that a crash moved past its recorded turn end hands off when current next
// checks it.
func (r *metabufRotation) load(ctx context.Context, turn *metabufTurn, storage Snapshot, metabuf string, members []string) error {
	recorded, found, err := r.history.MetabufTurn(ctx, metabuf)
	if err != nil {
		return err
	}
	member, usable := storage.recoveredMember(metabuf, members, recorded, found)
	if usable {
		turn.member, turn.end, turn.loaded = recorded.Member, recorded.End, true
		return nil
	}
	if found {
		slog.Warn("metabuf state is invalid; starting a new turn",
			"metabuf", metabuf, "member", recorded.Member, "turn-end", recorded.End, "new-member", member)
	}
	return r.switchTo(ctx, turn, metabuf, member, storage.Buffers[member])
}

// switchTo makes member current for one capacity from its write position.
// The switch is recorded before any article is written to the new member.
func (r *metabufRotation) switchTo(ctx context.Context, turn *metabufTurn, metabuf, member string, buffer *Buffer) error {
	_, capacity := buffer.Fill()
	end := buffer.End() + capacity
	if err := r.history.SetMetabufTurn(ctx, metabuf, articles.MetabufTurn{Member: member, End: end}); err != nil {
		return err
	}
	if turn.loaded && turn.member != member {
		slog.Info("metabuf switched member", "metabuf", metabuf, "from", turn.member, "to", member, "turn-end", end)
	}
	turn.member, turn.end, turn.loaded = member, end, true
	return nil
}

// leave ends the turn of a member that has just left the rotation of
// metabuf: when it is current, the next active member in storage becomes
// current and the switch is recorded. A turn not loaded since start is
// checked against the recorded one. Without an active member, the metabuf
// keeps its turn, and filings find it unavailable.
func (r *metabufRotation) leave(ctx context.Context, storage Snapshot, metabuf, member string) error {
	turn := r.turn(metabuf)
	turn.mu.Lock()
	defer turn.mu.Unlock()
	members := storage.activeMembers(metabuf)
	if len(members) == 0 {
		return nil
	}
	current := turn.member
	if !turn.loaded {
		recorded, found, err := r.history.MetabufTurn(ctx, metabuf)
		if err != nil || !found {
			return err
		}
		current = recorded.Member
	}
	if current != member {
		return nil
	}
	next := storage.memberAfter(metabuf, members, member)
	return r.switchTo(ctx, turn, metabuf, next, storage.Buffers[next])
}

// forget drops everything recorded about a metabuf that a sync removes:
// its turn and its ring horizon. A metabuf added again under the same name
// then starts like a new one, with a fresh turn and a horizon of zero, so an
// old horizon cannot drain the new members. A removed metabuf has no
// members, so nothing files to it while this runs.
func (r *metabufRotation) forget(ctx context.Context, metabuf string) error {
	turn := r.turn(metabuf)
	turn.mu.Lock()
	defer turn.mu.Unlock()
	if err := r.history.DeleteMetabufState(ctx, metabuf); err != nil {
		return err
	}
	turn.loaded, turn.member, turn.end = false, "", 0
	return nil
}

// memberActivation holds the turn locks of the metabufs that a sync adds
// members to, from placing the members until the sync has published them.
type memberActivation struct {
	rotation *metabufRotation
	pending  []pendingMember
}

type pendingMember struct {
	metabuf, member string
	turn            *metabufTurn
}

// placeAdded moves the members that next adds to a metabuf directly after
// the metabuf's current member in running, in the order they were staged.
// A metabuf without an active member keeps the staged order. The returned
// activation holds each such metabuf's turn lock, so the current member
// cannot change until the caller publishes next and calls activate, or
// gives up and calls cancel. It needs the Manager's lock, which no filing
// holds while it waits for a turn lock.
func (r *metabufRotation) placeAdded(ctx context.Context, running Snapshot, next *Snapshot) (*memberActivation, error) {
	activation := &memberActivation{rotation: r}
	type change struct {
		index int
		added []string
	}
	changes := make(map[string]change)
	var names []string
	for index, metabuf := range next.Config.Metabufs {
		var added []string
		for _, member := range metabuf.Members {
			if running.Buffers[member] == nil {
				added = append(added, member)
			}
		}
		if len(added) != 0 {
			changes[metabuf.Name] = change{index, added}
			names = append(names, metabuf.Name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		turn := r.turn(name)
		turn.mu.Lock()
		activation.pending = append(activation.pending, pendingMember{metabuf: name, member: changes[name].added[0], turn: turn})
		active := running.activeMembers(name)
		if len(active) == 0 {
			continue
		}
		if !turn.loaded {
			if err := r.load(ctx, turn, running, name, active); err != nil {
				activation.cancel()
				return nil, err
			}
		}
		current := turn.member
		if !slices.Contains(active, current) {
			current = running.memberAfter(name, active, current)
		}
		settings := &next.Config.Metabufs[changes[name].index]
		members := slices.DeleteFunc(slices.Clone(settings.Members), func(member string) bool {
			return slices.Contains(changes[name].added, member)
		})
		settings.Members = slices.Insert(members, slices.Index(members, current)+1, changes[name].added...)
	}
	return activation, nil
}

// activate makes the first added member of each metabuf current, now that
// published holds it, and releases the turn locks. The sync has already
// taken effect, so a failure to record a switch is only logged; the added
// member then gets its turn when the rotation reaches it.
func (a *memberActivation) activate(ctx context.Context, published Snapshot) {
	for _, pending := range a.pending {
		if err := a.rotation.switchTo(ctx, pending.turn, pending.metabuf, pending.member, published.Buffers[pending.member]); err != nil {
			slog.Warn("added metabuf member could not become current", "metabuf", pending.metabuf, "member", pending.member, "error", err)
		} else {
			pending.turn.generation = published.generation
		}
	}
	a.cancel()
}

// cancel releases the turn locks without changing the current members.
func (a *memberActivation) cancel() {
	for _, pending := range a.pending {
		pending.turn.mu.Unlock()
	}
	a.pending = nil
}

// validTurnEnd reports whether end can end a turn of buffer: a turn starts
// at a write position at or below the current one and lasts one capacity.
// A later end belongs to an earlier file of the same name.
func validTurnEnd(buffer *Buffer, end int64) bool {
	_, capacity := buffer.Fill()
	return capacity <= end && end <= buffer.End()+capacity
}

// activeMembers lists, in list order, the members of a metabuf that are
// active in this snapshot. It reads the retired flags from the snapshot's
// configuration, so it needs no lock. It is empty when the metabuf is
// unknown.
func (s Snapshot) activeMembers(metabuf string) []string {
	index := MetabufIndex(s.Config.Metabufs, metabuf)
	if index < 0 {
		return nil
	}
	var members []string
	for _, member := range s.Config.Metabufs[index].Members {
		settings := bufferIndex(s.Config.Buffers, member)
		if settings >= 0 && !s.Config.Buffers[settings].Retired && s.Buffers[member] != nil {
			members = append(members, member)
		}
	}
	return members
}

// recoveredMember applies the recovery rule for a recorded turn to this
// snapshot's active members, which must not be empty. The record is usable
// when it was found, names an active member, and has a turn end that fits
// that member's file; the recorded member is then current. A record naming
// a member that has left the rotation, such as one retired before its
// switch was recorded, hands off to the next active member, as the
// retirement would have. Otherwise the metabuf starts over with its first
// active member. It only reads, so stats can use it without the turn lock.
func (s Snapshot) recoveredMember(metabuf string, active []string, recorded articles.MetabufTurn, found bool) (member string, usable bool) {
	switch {
	case !found:
		return active[0], false
	case !slices.Contains(active, recorded.Member):
		return s.memberAfter(metabuf, active, recorded.Member), false
	case !validTurnEnd(s.Buffers[recorded.Member], recorded.End):
		return active[0], false
	}
	return recorded.Member, true
}

// metabufOf names the metabuf that member belongs to in this snapshot, or
// returns "" when no metabuf lists it.
func (s Snapshot) metabufOf(member string) string {
	for _, metabuf := range s.Config.Metabufs {
		if slices.Contains(metabuf.Members, member) {
			return metabuf.Name
		}
	}
	return ""
}

// memberAfter returns the first active member that follows member in the
// metabuf's list, wrapping around to the start. That is member itself when
// it is the only active member. A member not in the list is followed by
// the first active member.
func (s Snapshot) memberAfter(metabuf string, active []string, member string) string {
	list := s.Config.Metabufs[MetabufIndex(s.Config.Metabufs, metabuf)].Members
	start := slices.Index(list, member)
	for step := 1; step <= len(list); step++ {
		if candidate := list[(start+step)%len(list)]; slices.Contains(active, candidate) {
			return candidate
		}
	}
	return active[0]
}
