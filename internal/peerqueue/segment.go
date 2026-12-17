package peerqueue

import (
	"bufio"
	"cmp"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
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
// started in nanoseconds, or one more than that of the segment before it if the
// clock went back.
type segment struct {
	number int64
	path   string
	size   int64
	// Every entry before the offset next has been taken, except those that
	// were released.
	next     int64
	released []Entry
	// damaged is set once a line could not be read, and that was logged.
	damaged bool
}

func segmentPath(dir string, number int64) string {
	return filepath.Join(dir, fmt.Sprintf("%019d%s", number, segmentSuffix))
}

// findSegments returns the segments in dir, the oldest first. A missing
// directory has none.
func findSegments(dir string) ([]*segment, error) {
	files, err := os.ReadDir(dir) // Sorted by name.
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var segments []*segment
	for _, file := range files {
		name, found := strings.CutSuffix(file.Name(), segmentSuffix)
		number, err := strconv.ParseInt(name, 10, 64)
		if !found || err != nil {
			continue
		}
		info, err := file.Info()
		if err != nil {
			return nil, err
		}
		segments = append(segments, &segment{number: number, path: filepath.Join(dir, file.Name()), size: info.Size()})
	}
	return segments, nil
}

func (s *segment) started() time.Time { return time.Unix(0, s.number) }

// waiting reports whether take may have something to return.
func (s *segment) waiting() bool { return len(s.released) > 0 || s.next < s.size }

// take returns up to limit entries that nobody has taken, in the order they were
// appended. With an error it returns those before the place it cannot read.
func (s *segment) take(limit int) ([]Entry, error) {
	if len(s.released) > 0 {
		slices.SortFunc(s.released, func(a, b Entry) int { return cmp.Compare(a.offset, b.offset) })
		limit = min(limit, len(s.released))
		entries := s.released[:limit:limit]
		s.released = s.released[limit:]
		return entries, nil
	}
	file, err := os.Open(s.path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	lines := bufio.NewReaderSize(io.NewSectionReader(file, s.next, s.size-s.next), 64<<10)
	var entries []Entry
	for len(entries) < limit {
		line, err := lines.ReadString('\n')
		if err == io.EOF { // What is left has no line end, so it is no entry.
			s.next = s.size
			break
		}
		if err != nil {
			return entries, err
		}
		entry, ok := parseLine(line)
		if ok {
			entry.segment, entry.offset = s, s.next
			entries = append(entries, entry)
		} else if !s.damaged {
			s.damaged = true
			slog.Warn("outbound queue has lines that cannot be read, they are skipped", "file", s.path, "offset", s.next)
		}
		s.next += int64(len(line))
	}
	return entries, nil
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
