package peerqueue

import (
	"bufio"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"gonn/internal/nntpwire"
	"gonn/internal/spool"
)

const segmentSuffix = ".segment"

// segment is one file of a queue. Its number, also its name, is the time it was
// started in nanoseconds, or more if the clock went back: the sequences of its
// entries, number plus offset, come after those of the segment before it.
type segment struct {
	dir    string
	number int64
	// size is the length of the whole lines.
	size int64
	// Entries from the offset next on have not been taken. Of those before it,
	// held has the ones that are not settled, by sequence.
	next int64
	held map[int64]held
	// unread counts the entries from next on.
	unread int
	// changed is set while the progress file lacks something that is settled.
	changed bool
	// damaged is set once a line could not be read, and that was logged.
	damaged bool
}

// held is an entry that somebody has taken, or that Take returns again once it
// is due.
type held struct {
	entry Entry
	taken bool
	due   time.Time
}

func (s *segment) path() string {
	return filepath.Join(s.dir, fmt.Sprintf("%019d%s", s.number, segmentSuffix))
}

func (s *segment) started() time.Time { return time.Unix(0, s.number) }

// waiting is the number of entries that are not settled.
func (s *segment) waiting() int { return s.unread + len(s.held) }

func (s *segment) settled() bool { return s.next == s.size && len(s.held) == 0 }

// findSegments returns the numbers of the segments in dir, the oldest first. A
// missing directory has none.
func findSegments(dir string) ([]int64, error) {
	files, err := os.ReadDir(dir) // Sorted by name.
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var numbers []int64
	for _, file := range files {
		name, found := strings.CutSuffix(file.Name(), segmentSuffix)
		if number, err := strconv.ParseInt(name, 10, 64); found && err == nil {
			numbers = append(numbers, number)
		}
	}
	return numbers, nil
}

// loadSegment reads a segment and its progress. It reports whether the progress
// is of use: without it, every entry is waiting.
func loadSegment(dir string, number int64) (s *segment, progress bool, err error) {
	s = &segment{dir: dir, number: number, held: map[int64]held{}}
	// The progress comes first. If gonn runs, it can only be behind the segment
	// then, and if it has just been deleted, so has the segment.
	next, unsettled, progress := s.readProgress()
	info, err := os.Stat(s.path())
	if err != nil {
		return nil, false, err
	}
	s.size = info.Size()
	for {
		s.unread = 0
		s.size, err = s.scan(0, func(entry Entry) bool {
			if offset := entry.Sequence - number; offset >= next {
				s.unread++
			} else if unsettled[offset] {
				s.held[entry.Sequence] = held{entry: entry}
			}
			return true
		})
		if err != nil {
			return nil, false, err
		}
		if next <= s.size {
			break
		}
		// A power loss kept the progress and lost the end of the segment. What
		// is appended there now is not settled.
		next, progress = 0, false
		clear(s.held)
	}
	s.next = next
	return s, progress, nil
}

// scan calls each with the entries from offset on until it returns false. It
// returns the offset behind the last line it read. A last line without its end
// is not read.
func (s *segment) scan(offset int64, each func(Entry) bool) (int64, error) {
	file, err := os.Open(s.path())
	if err != nil {
		return offset, err
	}
	defer file.Close()
	lines := bufio.NewReaderSize(io.NewSectionReader(file, offset, s.size-offset), 64<<10)
	for {
		line, err := lines.ReadString('\n')
		if err == io.EOF {
			return offset, nil
		}
		if err != nil {
			return offset, err
		}
		entry, ok := parseLine(line)
		entry.segment, entry.Sequence = s, s.number+offset
		if !ok && !s.damaged {
			s.damaged = true
			slog.Warn("outbound queue has lines that cannot be read, they are skipped", "file", s.path(), "offset", offset)
		}
		offset += int64(len(line))
		if ok && !each(entry) {
			return offset, nil
		}
	}
}

// take is Queue.Take for one segment. With an error it returns the entries before
// the place it cannot read.
func (s *segment) take(now, cutoff time.Time, limit int) ([]Entry, error) {
	var entries []Entry
	take := func(entry Entry) bool {
		if entry.QueuedAt.After(cutoff) {
			s.held[entry.Sequence] = held{entry: entry, taken: true}
			entries = append(entries, entry)
		} else {
			delete(s.held, entry.Sequence)
			s.changed = true
		}
		return len(entries) < limit
	}
	var due []int64
	for sequence, h := range s.held {
		if !h.taken && !h.due.After(now) {
			due = append(due, sequence)
		}
	}
	slices.Sort(due)
	for _, sequence := range due {
		if !take(s.held[sequence].entry) {
			return entries, nil
		}
	}
	if s.next == s.size {
		return entries, nil
	}
	next, err := s.scan(s.next, func(entry Entry) bool {
		s.unread--
		return take(entry)
	})
	s.next = next
	if s.next == s.size {
		s.unread = 0 // Also if lines were damaged after they were counted.
	}
	return entries, err
}

// expired reports whether nobody has an entry of the segment, and all that wait
// are from cutoff or before, or their article is gone.
func (s *segment) expired(cutoff time.Time, gone func(spool.Token) bool) (bool, error) {
	expired := true
	check := func(entry Entry) bool {
		expired = !entry.QueuedAt.After(cutoff) || gone(entry.Token)
		return expired
	}
	for _, h := range s.held {
		if h.taken || !check(h.entry) {
			return false, nil
		}
	}
	_, err := s.scan(s.next, check)
	return expired && err == nil, err
}

// settleAll settles every entry but those whose sequence is in except, and
// returns how many it settled.
func (s *segment) settleAll(except []int64) int {
	before := s.waiting()
	maps.DeleteFunc(s.held, func(sequence int64, _ held) bool { return !slices.Contains(except, sequence) })
	s.next, s.unread, s.changed = s.size, 0, true
	return before - s.waiting()
}

// remove deletes the files of the segment. The progress goes last, so a crash
// in between brings nothing back. Open deletes what is left.
func (s *segment) remove() error {
	for _, path := range []string{s.path(), s.progressPath()} {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// line returns the entry as a line of a segment: the time, the token's buffer,
// position and length, and the Message-ID.
func (e Entry) line() []byte {
	return fmt.Appendf(nil, "%s %x %d %d %s\n", e.QueuedAt.UTC().Format(time.RFC3339Nano),
		e.Token.BufferID, e.Token.Position, e.Token.Length, e.MessageID)
}

func parseLine(line string) (Entry, bool) {
	fields := strings.Fields(line)
	if len(fields) != 5 {
		return Entry{}, false
	}
	at, timeErr := time.Parse(time.RFC3339Nano, fields[0])
	buffer, bufferErr := hex.DecodeString(fields[1])
	position, positionErr := strconv.ParseInt(fields[2], 10, 64)
	length, lengthErr := strconv.ParseInt(fields[3], 10, 64)
	if errors.Join(timeErr, bufferErr, positionErr, lengthErr) != nil || len(buffer) != 16 ||
		!nntpwire.ValidMessageID(fields[4]) {
		return Entry{}, false
	}
	return Entry{
		QueuedAt:  at,
		Token:     spool.Token{BufferID: [16]byte(buffer), Position: position, Length: length},
		MessageID: fields[4],
	}, true
}
