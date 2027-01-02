package articles

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"math"
	"time"

	"github.com/isotopp/gonn/internal/spool"
)

// The keys of the store, by their first byte. Numbers in keys are big endian,
// so that they sort.
//
//	h week(2) hash(16)        -> history ID           history, by week of arrival
//	a history ID(8)           -> article row          articles with a body
//	g length group number(8)  -> Message-ID           numbers of available articles
//	b buffer(16) history ID(8)-> nothing              references to a cycbuff, in filing order
//	n group                   -> last number          high-water mark, never lowered
//	o Message-ID              -> deadline, key, account  post ownership
//	w week(2)                 -> span                 the weeks that have history
//	m metabuf                 -> turn, ring horizon and its arrival
//	i                         -> last history ID
//	f                         -> week                 the newest one that expiry has begun to forget
//
// The writer keeps these rows together. These rules hold after every commit:
//
//   - An article row has a history entry with its ID, and a reference in its
//     buffer. There are no other references.
//   - Every group and number in the row of an available article is in g, and
//     nothing else is. Withdrawing an article removes it there. Its row and
//     its reference stay until the body is cleared.
//   - No number is above the mark of its group, and no ID above the last one.
//   - A week with history is in w. The articles with a body that were filed
//     into it have their IDs within its span.
//
// Week 0 stands for no week. It is searched after all others. Expiry copies
// the entries there that outlive their week because the body is retained, and
// then deletes the week as one range. So week 0 has only entries with a body.
// When the body is cleared, the entry goes back to its own week, where the
// next expiry finds it.
const (
	historyPrefix   = 'h'
	articlePrefix   = 'a'
	groupPrefix     = 'g'
	referencePrefix = 'b'
	markPrefix      = 'n'
	ownerPrefix     = 'o'
	weekPrefix      = 'w'
	metabufPrefix   = 'm'
	lastIDKey       = "i"
	forgottenKey    = "f"
)

// hash stands for a Message-ID in the keys of history. It is shorter than
// most IDs, and all are equally long.
type hash [16]byte

func hashOf(messageID string) hash {
	sum := sha256.Sum256([]byte(messageID))
	return hash(sum[:16])
}

// week counts the weeks since 1970. Times before the second week of 1970
// count as week 1, because 0 is special.
type week uint16

const outlived week = 0

const weekLength = 7 * 24 * 60 * 60 // seconds

func weekOf(t time.Time) week {
	return week(min(max(t.Unix()/weekLength, 1), math.MaxUint16))
}

// datedBefore reports whether every article that arrived in the week is dated
// before cutoff.
func (w week) datedBefore(cutoff time.Time) bool {
	end := time.Unix((int64(w)+1)*weekLength, 0)
	return w < math.MaxUint16 && !end.Add(maxDateAhead).After(cutoff)
}

func historyKey(w week, h hash) []byte {
	key := make([]byte, 0, 1+2+len(h))
	key = binary.BigEndian.AppendUint16(append(key, historyPrefix), uint16(w))
	return append(key, h[:]...)
}

func articleKey(id int64) []byte {
	return binary.BigEndian.AppendUint64(append(make([]byte, 0, 9), articlePrefix), uint64(id))
}

// groupKey has the length of the name before it, so that no group's numbers
// can be taken for those of another, whatever the names are.
func groupKey(group string, number uint64) []byte {
	key := append(make([]byte, 0, 1+2+len(group)+8), groupPrefix)
	key = append(binary.AppendUvarint(key, uint64(len(group))), group...)
	return binary.BigEndian.AppendUint64(key, number)
}

func articleID(key []byte) (int64, error) { return decodeNumber(key[1:]) }

// referenceKey takes the ID unsigned, because the end of a range can be above
// the highest one.
func referenceKey(buffer [16]byte, id uint64) []byte {
	key := append(make([]byte, 0, 1+16+8), referencePrefix)
	return binary.BigEndian.AppendUint64(append(key, buffer[:]...), id)
}

func referenceID(key []byte) (int64, error) { return decodeNumber(key[1+16:]) }

func stringKey(prefix byte, name string) []byte {
	return append(append(make([]byte, 0, 1+len(name)), prefix), name...)
}

// keyName is the name in a stringKey.
func keyName(key []byte) string { return string(key[1:]) }

func weekKey(w week) []byte {
	return binary.BigEndian.AppendUint16([]byte{weekPrefix}, uint16(w))
}

// errCorrupt says that a row cannot be what the store wrote. Pebble checks
// the checksum of what it reads, so this is a fault of gonn and not of the
// disk.
var errCorrupt = errors.New("article store: malformed entry")

// number encodes an ID or an article number as a value.
func number(n int64) []byte { return binary.BigEndian.AppendUint64(nil, uint64(n)) }

func decodeNumber(value []byte) (int64, error) {
	if len(value) != 8 {
		return 0, errCorrupt
	}
	return int64(binary.BigEndian.Uint64(value)), nil
}

// span is from the first to the last history ID that was filed into a week.
// Both are 0 if the week has only entries that came back from week 0.
type span struct{ first, last int64 }

func (s span) encode() []byte { return append(number(s.first), number(s.last)...) }

func decodeSpan(value []byte) (span, error) {
	if len(value) != 16 {
		return span{}, errCorrupt
	}
	first, _ := decodeNumber(value[:8])
	last, _ := decodeNumber(value[8:])
	return span{first, last}, nil
}

// articleRow is what the store keeps about an article with a body.
type articleRow struct {
	withdrawn       bool
	token           spool.Token
	posted, arrived time.Time
	messageID       string
	// groups are the groups the article is filed in, in Newsgroups order.
	groups []GroupMembership
}

func (a *articleRow) encode() []byte {
	b := make([]byte, 0, 80+len(a.messageID)+32*len(a.groups))
	flags := byte(0)
	if a.withdrawn {
		flags = 1
	}
	b = append(append(b, flags), a.token.BufferID[:]...)
	b = binary.AppendUvarint(binary.AppendUvarint(b, uint64(a.token.Position)), uint64(a.token.Length))
	b = appendTime(appendTime(b, a.posted), a.arrived)
	b = appendString(b, a.messageID)
	for _, group := range a.groups {
		b = binary.AppendUvarint(appendString(b, group.Group), uint64(group.Number))
	}
	return b
}

func decodeArticle(value []byte) (articleRow, error) {
	r := reader{rest: value}
	row := articleRow{withdrawn: r.bytes(1)[0] != 0}
	row.token.BufferID = [16]byte(r.bytes(16))
	row.token.Position, row.token.Length = int64(r.uvarint()), int64(r.uvarint())
	row.posted, row.arrived = r.time(), r.time()
	row.messageID = r.string()
	for !r.bad && len(r.rest) > 0 {
		row.groups = append(row.groups, GroupMembership{Group: r.string(), Number: int64(r.uvarint())})
	}
	if r.bad {
		return articleRow{}, errCorrupt
	}
	return row, nil
}

type ownerRow struct {
	expires time.Time
	key     [32]byte
	account string
}

func (o *ownerRow) encode() []byte {
	b := appendTime(make([]byte, 0, 60), o.expires)
	return append(append(b, o.key[:]...), o.account...)
}

func decodeOwner(value []byte) (ownerRow, error) {
	r := reader{rest: value}
	row := ownerRow{expires: r.time(), key: [32]byte(r.bytes(32)), account: string(r.rest)}
	if r.bad {
		return ownerRow{}, errCorrupt
	}
	return row, nil
}

// metabufRow is what the store keeps about a metabuf. The arrival of the
// article at the ring horizon is kept here, because that article is gone. It
// is zero if it is not known.
type metabufRow struct {
	turn    MetabufTurn
	horizon int64
	arrived time.Time
}

func (m *metabufRow) encode() []byte {
	b := appendString(make([]byte, 0, 60), m.turn.Member)
	b = binary.AppendUvarint(binary.AppendUvarint(b, uint64(m.turn.End)), uint64(m.horizon))
	return appendTime(b, m.arrived)
}

func decodeMetabuf(value []byte) (metabufRow, error) {
	r := reader{rest: value}
	row := metabufRow{turn: MetabufTurn{Member: r.string(), End: int64(r.uvarint())}}
	row.horizon, row.arrived = int64(r.uvarint()), r.time()
	if r.bad {
		return metabufRow{}, errCorrupt
	}
	return row, nil
}

func appendTime(b []byte, t time.Time) []byte {
	return binary.AppendUvarint(binary.AppendVarint(b, t.Unix()), uint64(t.Nanosecond()))
}

func appendString(b []byte, s string) []byte {
	return append(binary.AppendUvarint(b, uint64(len(s))), s...)
}

// reader takes a value apart. After the first thing that does not fit, bad is
// set and everything is zero.
type reader struct {
	rest []byte
	bad  bool
}

func (r *reader) bytes(n uint64) []byte {
	if r.bad || uint64(len(r.rest)) < n {
		r.bad = true
		return make([]byte, min(n, 32)) // Long enough for the fixed fields.
	}
	b := r.rest[:n]
	r.rest = r.rest[n:]
	return b
}

func (r *reader) uvarint() uint64 {
	v, n := binary.Uvarint(r.rest)
	if n <= 0 {
		r.bad = true
		return 0
	}
	r.rest = r.rest[n:]
	return v
}

func (r *reader) time() time.Time {
	seconds, n := binary.Varint(r.rest)
	if n <= 0 {
		r.bad = true
		return time.Time{}
	}
	r.rest = r.rest[n:]
	return time.Unix(seconds, int64(r.uvarint())).UTC()
}

func (r *reader) string() string {
	n := r.uvarint()
	if b := r.bytes(n); !r.bad {
		return string(b)
	}
	return ""
}
