package main

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"

	"gonn/internal/metadata"
	"gonn/internal/spool"
)

var (
	errMetabufUnavailable = errors.New("article storage destination is unavailable")
	errMemberRetired      = errors.New("article storage destination was retired")
)

// metabufRotation writes each metabuf sequentially: every article goes to
// the metabuf's current member. A member's turn starts at its write
// position and ends one data capacity later. When the next record would
// pass the turn end, the next active member in list order becomes current
// first. A turn therefore never overwrites its own records: each member
// overwrites only its previous contents, oldest first. The current member
// and its turn end are kept in the metadata database and written before the
// first article goes to a new current member.
//
// Each metabuf has its own turn lock, held from choosing the member until
// the article's spool append is done, so concurrent filings never write
// past the end of a turn. Appends to one cycbuff are serialized by its spool
// writer lock anyway. Lock order: turn lock, buffer gate, spool writer.
type metabufRotation struct {
	history *metadata.Store
	mu      sync.Mutex
	turns   map[string]*metabufTurn
}

// metabufTurn is the in-memory turn of one metabuf. Its fields are read and
// written only under mu. Until loaded, the recorded turn has not been read.
type metabufTurn struct {
	mu     sync.Mutex
	loaded bool
	member string
	end    int64
}

func newMetabufRotation(history *metadata.Store) *metabufRotation {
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

// store appends an article to the current member of metabuf, with the
// membership and retirement published in storage. It returns the token and
// the release of the member's buffer gate, which the caller holds until the
// article's metadata is filed. A spool.ErrRecordDoesNotFit error means the
// article cannot be stored in the current member.
func (r *metabufRotation) store(ctx context.Context, storage activeStorage, metabuf string, raw []byte, protected spool.Token) (spool.Token, func(), error) {
	turn := r.turn(metabuf)
	turn.mu.Lock()
	defer turn.mu.Unlock()
	buffer, err := r.current(ctx, turn, storage, metabuf, len(raw))
	if err != nil {
		return spool.Token{}, nil, err
	}
	release, writable := buffer.beginWrite()
	if !writable {
		return spool.Token{}, nil, errMemberRetired
	}
	token, err := buffer.StorePreserving(raw, protected)
	if err != nil {
		release()
		return spool.Token{}, nil, err
	}
	return token, release, nil
}

// current returns the member an article of length bytes goes to, after
// switching to the next member if the article's record would pass the end of
// the current turn, or the current member has left the rotation. An article
// too large for the current member never switches; the spool refuses it. It
// requires turn.mu.
func (r *metabufRotation) current(ctx context.Context, turn *metabufTurn, storage activeStorage, metabuf string, length int) (*storageBuffer, error) {
	members := storage.activeMembers(metabuf)
	if len(members) == 0 {
		return nil, errMetabufUnavailable
	}
	if !turn.loaded {
		if err := r.load(ctx, turn, storage, metabuf, members); err != nil {
			return nil, err
		}
	}
	buffer := storage.buffers[turn.member]
	if !slices.Contains(members, turn.member) ||
		buffer.Fits(length) && buffer.End()+spool.RecordSize(length) > turn.end {
		next := storage.memberAfter(metabuf, members, turn.member)
		if err := r.switchTo(ctx, turn, metabuf, next, storage.buffers[next]); err != nil {
			return nil, err
		}
	}
	return storage.buffers[turn.member], nil
}

// load adopts the recorded turn when it names an active member and a turn
// end that fits that member's file. Otherwise, the metabuf starts over with
// its first active member. A member that a crash moved past its recorded
// turn end hands off when current next checks it.
func (r *metabufRotation) load(ctx context.Context, turn *metabufTurn, storage activeStorage, metabuf string, members []string) error {
	recorded, found, err := r.history.MetabufTurn(ctx, metabuf)
	if err != nil {
		return err
	}
	if found && slices.Contains(members, recorded.Member) && validTurnEnd(storage.buffers[recorded.Member], recorded.End) {
		turn.member, turn.end, turn.loaded = recorded.Member, recorded.End, true
		return nil
	}
	if found {
		slog.Warn("metabuf state is invalid; starting with the first active member",
			"metabuf", metabuf, "member", recorded.Member, "turn-end", recorded.End)
	}
	return r.switchTo(ctx, turn, metabuf, members[0], storage.buffers[members[0]])
}

// switchTo makes member current for one capacity from its write position.
// The switch is recorded before any article is written to the new member.
func (r *metabufRotation) switchTo(ctx context.Context, turn *metabufTurn, metabuf, member string, buffer *storageBuffer) error {
	_, capacity := buffer.Fill()
	end := buffer.End() + capacity
	if err := r.history.SetMetabufTurn(ctx, metabuf, metadata.MetabufTurn{Member: member, End: end}); err != nil {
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
func (r *metabufRotation) leave(ctx context.Context, storage activeStorage, metabuf, member string) error {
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
	return r.switchTo(ctx, turn, metabuf, next, storage.buffers[next])
}

// validTurnEnd reports whether end can end a turn of buffer: a turn starts
// at a write position at or below the current one and lasts one capacity.
// A later end belongs to an earlier file of the same name.
func validTurnEnd(buffer *storageBuffer, end int64) bool {
	_, capacity := buffer.Fill()
	return capacity <= end && end <= buffer.End()+capacity
}

// activeMembers lists, in list order, the members of a metabuf that are
// active in this snapshot. It reads the retired flags from the snapshot's
// configuration, so it needs no lock. It is empty when the metabuf is
// unknown.
func (s activeStorage) activeMembers(metabuf string) []string {
	index := metabufIndex(s.config.Metabufs, metabuf)
	if index < 0 {
		return nil
	}
	var members []string
	for _, member := range s.config.Metabufs[index].Members {
		settings := bufferIndex(s.config.Buffers, member)
		if settings >= 0 && !s.config.Buffers[settings].Retired && s.buffers[member] != nil {
			members = append(members, member)
		}
	}
	return members
}

// memberAfter returns the first active member that follows member in the
// metabuf's list, wrapping around to the start. That is member itself when
// it is the only active member. A member not in the list is followed by
// the first active member.
func (s activeStorage) memberAfter(metabuf string, active []string, member string) string {
	list := s.config.Metabufs[metabufIndex(s.config.Metabufs, metabuf)].Members
	start := slices.Index(list, member)
	for step := 1; step <= len(list); step++ {
		if candidate := list[(start+step)%len(list)]; slices.Contains(active, candidate) {
			return candidate
		}
	}
	return active[0]
}
