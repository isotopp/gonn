package headerfile

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

// blockSize is the size of each block of a segment. A block is written once,
// whole, and never changed, so block n begins at n times this size, and a
// segment can be read from its end.
//
// A block has these parts, one after the other, with zeros behind the last:
//
//	header    magic, checksum of all that follows, number of rows, and the ends
//	          of names, groups, subjects and authors; and the number of rows
//	          in the blocks before it in its segment
//	columns   for each row its history ID, the hashes of its Message-ID and of
//	          its parent's, its time of arrival and its date, and where its
//	          part of groups, subjects and authors begins
//	names     the groups that the rows name, each once
//	groups    for each row the place of each group in names, and the number there
//	subjects  the folded subjects
//	authors   the folded names and addresses
//
// All subjects lie together, so a word is searched in all of them at once.
// Numbers are little-endian, those in groups are varints.
//
// A change of anything here is a new format, and needs another formatName.
const blockSize = 256 << 10

const (
	blockMagic  = 0x31486e67 // "gnH1"
	blockHeader = 8 * 4

	// endOfText and endOfName are never in a folded text.
	endOfText = 0
	endOfName = 1

	// What a row holds at most, so that one always fits in a block. A name or
	// an address is rarely longer than this, and a group with a longer name
	// cannot be selected over NNTP.
	maxSubject   = 1000
	maxName      = 200
	maxAddress   = 254
	maxGroups    = 100
	maxGroupName = 497
)

// The columns, by where they begin in a block of one row. The value for row n
// is n times its width behind the beginning, which is times the number of rows.
const (
	columnID      = 0
	columnMessage = columnID + 8
	columnParent  = columnMessage + 8
	columnArrived = columnParent + 8
	columnPosted  = columnArrived + 4
	columnGroups  = columnPosted + 4
	columnSubject = columnGroups + 4
	columnAuthor  = columnSubject + 4
	columnsWidth  = columnAuthor + 4
)

var errDamaged = errors.New("damaged block of the header file")

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// Row is what the file keeps of an article. The texts are decoded, and folded
// by the file.
type Row struct {
	// ID is the article's history ID. It rises from row to row.
	ID              int64
	Arrived, Posted time.Time
	Groups          []Group
	// Parent is the Message-ID of the article that this one answers, or empty.
	MessageID, Parent      string
	Subject, Name, Address string
}

// Group is a group of an article, and the article's number in it.
type Group struct {
	Name   string
	Number int64
}

// HashOf stands for a Message-ID in a row. It is never 0, which stands for
// none. Two IDs could have the same one, so what is found by it must be
// compared with the article.
func HashOf(messageID string) uint64 {
	sum := sha256.Sum256([]byte(messageID))
	return max(binary.LittleEndian.Uint64(sum[:]), 1)
}

// seconds is a time in a row, from 1970 to 2106.
func seconds(t time.Time) uint32 { return uint32(min(max(t.Unix(), 0), math.MaxUint32)) }

// blockWriter collects the rows of a block.
type blockWriter struct {
	size int
	// columns has the rows one after the other, not yet by column.
	columns                          []byte
	names, groups, subjects, authors []byte
	// places has the place of each group in names.
	places map[string]int
}

func newBlockWriter(size int) *blockWriter {
	return &blockWriter{size: size, places: map[string]int{}}
}

func (w *blockWriter) rows() int { return len(w.columns) / columnsWidth }

// add adds a row, unless there is no room for it. A new block always has.
func (w *blockWriter) add(row Row) bool {
	subject := Fold(row.Subject, maxSubject)
	name, address := Fold(row.Name, maxName), Fold(row.Address, maxAddress)
	var groups []byte
	var newNames []string
	newBytes, kept := 0, 0
	for _, group := range row.Groups {
		if len(group.Name) > maxGroupName || kept == maxGroups {
			continue
		}
		kept++
		place, found := w.places[group.Name]
		if !found {
			place = len(w.places)
			w.places[group.Name] = place
			newNames, newBytes = append(newNames, group.Name), newBytes+len(group.Name)+1
		}
		groups = binary.AppendUvarint(binary.AppendUvarint(groups, uint64(place)), uint64(group.Number))
	}
	used := blockHeader + len(w.columns) + len(w.names) + len(w.groups) + len(w.subjects) + len(w.authors)
	if used+columnsWidth+newBytes+len(groups)+len(subject)+1+len(name)+1+len(address)+1 > w.size {
		for _, name := range newNames {
			delete(w.places, name)
		}
		return false
	}
	parent := uint64(0)
	if row.Parent != "" {
		parent = HashOf(row.Parent)
	}
	le := binary.LittleEndian
	w.columns = le.AppendUint64(w.columns, uint64(row.ID))
	w.columns = le.AppendUint64(w.columns, HashOf(row.MessageID))
	w.columns = le.AppendUint64(w.columns, parent)
	for _, n := range []uint32{seconds(row.Arrived), seconds(row.Posted), uint32(len(w.groups)), uint32(len(w.subjects)), uint32(len(w.authors))} {
		w.columns = le.AppendUint32(w.columns, n)
	}
	for _, name := range newNames {
		w.names = append(append(w.names, name...), endOfText)
	}
	w.groups = append(w.groups, groups...)
	w.subjects = append(append(w.subjects, subject...), endOfText)
	w.authors = append(append(w.authors, name...), endOfName)
	w.authors = append(append(w.authors, address...), endOfText)
	return true
}

// encode writes the block to raw, which has its size. The rows stay in the
// writer. before is the number of rows in the blocks before it in its segment.
func (w *blockWriter) encode(raw []byte, before int) {
	clear(raw)
	le, rows := binary.LittleEndian, w.rows()
	for i := range rows {
		row := w.columns[i*columnsWidth:][:columnsWidth]
		for from := 0; from < columnsWidth; {
			width := 4
			if from < columnArrived {
				width = 8
			}
			copy(raw[blockHeader+from*rows+i*width:], row[from:from+width])
			from += width
		}
	}
	end := blockHeader + len(w.columns)
	for i, part := range [][]byte{w.names, w.groups, w.subjects, w.authors} {
		copy(raw[end:], part)
		end += len(part)
		le.PutUint32(raw[12+4*i:], uint32(end))
	}
	le.PutUint32(raw, blockMagic)
	le.PutUint32(raw[8:], uint32(rows))
	le.PutUint32(raw[28:], uint32(before))
	le.PutUint32(raw[4:], crc32.Checksum(raw[8:], castagnoli))
}

// reset starts a new block.
func (w *blockWriter) reset() {
	w.columns, w.names, w.groups = w.columns[:0], w.names[:0], w.groups[:0]
	w.subjects, w.authors = w.subjects[:0], w.authors[:0]
	clear(w.places)
}

// block reads a block. Its methods return parts of it.
type block struct {
	// before is the number of rows in the blocks before it in its segment.
	rows, before int
	columns      []byte
	// The parts, each with those behind it.
	names, numbers, subjects, authors []byte
}

// openBlock checks a block, which must be whole. What it returns uses raw.
func openBlock(raw []byte) (block, error) {
	le := binary.LittleEndian
	if len(raw) < blockHeader || le.Uint32(raw) != blockMagic || le.Uint32(raw[4:]) != crc32.Checksum(raw[8:], castagnoli) {
		return block{}, errDamaged
	}
	b := block{rows: int(le.Uint32(raw[8:])), before: int(le.Uint32(raw[28:]))}
	ends := []int{blockHeader, blockHeader + b.rows*columnsWidth}
	for i := range 4 {
		ends = append(ends, int(le.Uint32(raw[12+4*i:])))
	}
	if !slices.IsSorted(ends) || ends[5] > len(raw) {
		return block{}, errDamaged
	}
	b.columns, b.names, b.numbers = raw[ends[0]:ends[1]], raw[ends[1]:ends[2]], raw[ends[2]:ends[3]]
	b.subjects, b.authors = raw[ends[3]:ends[4]], raw[ends[4]:ends[5]]
	return b, nil
}

func (b *block) long(column, i int) uint64 {
	return binary.LittleEndian.Uint64(b.columns[column*b.rows+8*i:])
}

func (b *block) short(column, i int) uint32 {
	return binary.LittleEndian.Uint32(b.columns[column*b.rows+4*i:])
}

func (b *block) id(i int) int64       { return int64(b.long(columnID, i)) }
func (b *block) message(i int) uint64 { return b.long(columnMessage, i) }
func (b *block) parent(i int) uint64  { return b.long(columnParent, i) }
func (b *block) arrived(i int) uint32 { return b.short(columnArrived, i) }
func (b *block) posted(i int) uint32  { return b.short(columnPosted, i) }

// part returns what belongs to row i of a part of the block.
func (b *block) part(part []byte, column, i int) []byte {
	end := len(part)
	if i+1 < b.rows {
		end = int(b.short(column, i+1))
	}
	return part[b.short(column, i):end]
}

func (b *block) subject(i int) []byte {
	return bytes.TrimSuffix(b.part(b.subjects, columnSubject, i), []byte{endOfText})
}

// author returns the name and the address, with endOfName between them.
func (b *block) author(i int) []byte {
	return bytes.TrimSuffix(b.part(b.authors, columnAuthor, i), []byte{endOfText})
}

// hits returns rows of the block as hits. They use nothing of the block.
func (b *block) hits(rows []int) []Hit {
	if len(rows) == 0 {
		return nil
	}
	names := strings.Split(string(b.names), string(rune(endOfText)))
	hits := make([]Hit, 0, len(rows))
	for _, i := range rows {
		hit := Hit{
			ID: b.id(i), Message: b.message(i), Parent: b.parent(i),
			Arrived: time.Unix(int64(b.arrived(i)), 0), Posted: time.Unix(int64(b.posted(i)), 0),
		}
		for place, number := range b.memberships(i) {
			hit.Groups = append(hit.Groups, Group{names[place], number})
		}
		hits = append(hits, hit)
	}
	return hits
}

// memberships gives the places in names of a row's groups, and the numbers.
func (b *block) memberships(i int) func(yield func(place int, number int64) bool) {
	return func(yield func(int, int64) bool) {
		for rest := b.part(b.numbers, columnGroups, i); len(rest) > 0; {
			place, n := binary.Uvarint(rest)
			number, m := binary.Uvarint(rest[n:])
			if !yield(int(place), int64(number)) {
				return
			}
			rest = rest[n+m:]
		}
	}
}

// isIn reports whether row i is in one of the groups that covered names by
// their places.
func (b *block) isIn(i int, covered []bool) bool {
	for rest := b.part(b.numbers, columnGroups, i); len(rest) > 0; {
		place, n := binary.Uvarint(rest)
		if covered[place] {
			return true
		}
		_, m := binary.Uvarint(rest[n:])
		rest = rest[n+m:]
	}
	return false
}

// arrivedBefore reports whether all rows arrived before a time.
func (b *block) arrivedBefore(at uint32) bool {
	for i := b.rows - 1; i >= 0; i-- {
		if b.arrived(i) >= at {
			return false
		}
	}
	return true
}

// search appends the newest rows that match to found, the newest first, and at
// most limit of them.
func (b *block) search(q *query, groups *cover, limit int, found []int) []int {
	covered, any, all := groups.of(b.names)
	if !any {
		return found
	}
	matches := func(i int) bool {
		if q.before != 0 && b.id(i) >= q.before || b.posted(i) < q.from || uint64(b.posted(i)) >= q.to {
			return false
		}
		for _, word := range q.subject {
			if !bytes.Contains(b.part(b.subjects, columnSubject, i), word) {
				return false
			}
		}
		for _, word := range q.author {
			if !bytes.Contains(b.part(b.authors, columnAuthor, i), word) {
				return false
			}
		}
		return covered == nil || b.isIn(i, covered)
	}

	// The longest word is likely the rarest. It is searched in all rows at
	// once, and only the rows that have it are looked at.
	part, column := b.subjects, columnSubject
	var longest []byte
	for _, word := range q.subject {
		if len(word) > len(longest) {
			longest = word
		}
	}
	for _, word := range q.author {
		if len(word) > len(longest) {
			part, column, longest = b.authors, columnAuthor, word
		}
	}
	before := len(found)
	if len(longest) == 0 || q.message != 0 || q.parent != 0 {
		for i := b.rows - 1; i >= 0 && len(found)-before < limit; i-- {
			if (q.parent == 0 || b.parent(i) == q.parent) && (q.message == 0 || b.message(i) == q.message) && matches(i) {
				found = append(found, i)
			}
		}
		return found
	}
	// Rows in groups that are not covered are passed over before the search. If it
	// found the word there too, its time would tell how often hidden articles have
	// it.
	for first := 0; first < b.rows; first++ {
		end := b.rows
		if !all {
			for first < b.rows && !b.isIn(first, covered) {
				first++
			}
			for end = first; end < b.rows && b.isIn(end, covered); {
				end++
			}
		}
		found = b.find(part, column, longest, first, end, matches, found)
		first = end // This one is not covered.
	}
	slices.Reverse(found[before:])
	return found[:before+min(len(found)-before, limit)]
}

// find appends those of the rows from first to before end that have a word in a
// part of the block and match.
func (b *block) find(part []byte, column int, word []byte, first, end int, matches func(i int) bool, found []int) []int {
	if first >= end {
		return found
	}
	if end < b.rows {
		part = part[:b.short(column, end)]
	}
	for i := first; i < end; i++ {
		at := int(b.short(column, i))
		next := bytes.Index(part[at:], word)
		if next < 0 {
			break
		}
		at += next
		i += sort.Search(end-i, func(n int) bool { return int(b.short(column, i+n)) > at }) - 1
		if matches(i) {
			found = append(found, i)
		}
	}
	return found
}
