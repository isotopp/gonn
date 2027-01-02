package nntp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/nntpwire"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/searchlimit"
)

const (
	// searchBatch is how many articles XPAT reads before it writes the
	// lines of those that match.
	searchBatch = 512
	// searchReaders is how many goroutines read them, searchPart articles at
	// a time each.
	searchReaders = 4
	searchPart    = 16
	// searchOutput is how many bytes of lines are collected before they are
	// written. The search gives its place back while it writes, so it does
	// that rarely. But it reads no further with as many, since a header can be
	// as long as an article.
	searchOutput = 64 << 10
	// longLine is how long a line is that ends the reading of a part if there
	// are enough bytes. After one, the search reads single articles.
	longLine = searchOutput / searchPart
)

// errSearchPanic is the error of a search that an article made panic.
var errSearchPanic = errors.New("panic")

// readerSearch answers XPAT of RFC 2980 §2.9: the lines that XHDR gives, of
// the articles whose field matches a pattern. Several patterns are one, with
// a blank between them. The answer is 221 also if nothing matches, or if the
// range has no articles.
//
// The command line limits the pattern to less than nntpCommandSize bytes.
func (s *nntpSession) readerSearch(ctx context.Context, view *reader.View, command, args string) error {
	blank := func(r rune) bool { return r == ' ' || r == '\t' }
	field, rest := nntpwire.SplitToken(args)
	where, rest := nntpwire.SplitToken(strings.TrimLeftFunc(rest, blank))
	words := strings.FieldsFunc(rest, blank)
	if !validHeaderField(field) || len(words) == 0 {
		return s.reply(501, "Expected a field name, a range or Message-ID, and a pattern")
	}
	if unknownMetadata(field) {
		return s.reply(503, command+" not permitted on "+field)
	}
	search := fieldSearch{field, parseXPATPattern(strings.Join(words, " "))}
	if nntpwire.ValidMessageID(where) {
		return s.searchByMessageID(ctx, view, where, search)
	}
	numbers, valid := parseReaderRange(where)
	if !valid {
		return s.reply(501, "Invalid article range")
	}
	group, selected := view.Group(s.readerGroup)
	if !selected {
		return s.reply(412, "No newsgroup selected")
	}
	return s.whileConnected(ctx, true, func(ctx context.Context) error {
		running, err := s.service.searches.Begin(ctx, searchlimit.XPAT, s.readerIdentity.AccountID())
		if errors.Is(err, searchlimit.ErrTooMany) {
			return s.unable(counters.ReaderBusy, 403, "Too many searches at once; try again later")
		}
		if err != nil {
			return err
		}
		defer running.End()
		return s.searchRange(ctx, running, group, numbers, search)
	})
}

func (s *nntpSession) searchByMessageID(ctx context.Context, view *reader.View, id string, search fieldSearch) error {
	found, err := view.Article(ctx, id)
	if errors.Is(err, reader.ErrNoArticle) {
		return s.reply(430, "No article with that Message-ID")
	}
	if err != nil {
		return s.reply(403, "Article temporarily unavailable")
	}
	var line string
	err = withoutPanic(func() (err error) {
		line, err = search.line(ctx, id, found)
		return err
	})
	if errors.Is(err, errSearchPanic) {
		slog.Error("a search failed", "command", "XPAT", "message-id", id, "error", err)
		return s.reply(403, "Article temporarily unavailable")
	}
	if err != nil {
		return err // The time is over.
	}
	if err := s.reply(221, "Headers follow"); err != nil {
		return err
	}
	output := s.block()
	if _, err := output.WriteString(line); err != nil {
		return err
	}
	return finishReaderBlock(output)
}

// searchRange reads a range in batches, and writes the lines as soon as there are
// searchOutput bytes of them. While it writes, the client decides how long that
// takes, so other accounts can have the place meanwhile.
func (s *nntpSession) searchRange(ctx context.Context, running *searchlimit.Search, group reader.Group, numbers readerRange, search fieldSearch) error {
	// As OVER: arrivals cannot extend a running command.
	stats, err := group.Watermarks(ctx)
	if err != nil {
		return s.reply(403, "Group temporarily unavailable")
	}
	started := false
	var output bytes.Buffer
	write := func() error {
		running.Pause()
		if !started {
			started = true
			if err := s.reply(221, "Headers follow"); err != nil {
				return err
			}
		}
		lines := s.block()
		if _, err := output.WriteTo(lines); err != nil {
			return err
		}
		return lines.Flush()
	}
	batch := make([]articles.GroupArticle, 0, searchBatch)
	part := searchPart
	readBatch := func() error {
		for rest := batch; len(rest) > 0; {
			if err := running.Resume(ctx); err != nil {
				return err
			}
			lines, err := s.service.readBatch(ctx, group, rest, part, searchOutput-output.Len(), search)
			if err != nil {
				return err
			}
			rest = rest[len(lines):]
			for _, line := range lines {
				output.WriteString(line)
				if len(line) > longLine {
					part = 1
				}
			}
			if output.Len() >= searchOutput {
				if err := write(); err != nil {
					return err
				}
			}
		}
		batch = batch[:0]
		return nil
	}
	err = group.Walk(ctx, numbers.first, min(numbers.last, stats.High), func(entry articles.GroupArticle) error {
		if batch = append(batch, entry); len(batch) < searchBatch {
			return nil
		}
		return readBatch()
	})
	if err == nil {
		err = readBatch()
	}
	switch {
	case err == nil:
		output.WriteString(".\r\n")
		return write()
	case started || ctx.Err() != nil:
		return err
	default:
		return s.reply(403, "Headers temporarily unavailable")
	}
}

// readBatch returns the lines of the first entries, empty for one that does not
// match or has gone. These are all entries, unless their lines come to size bytes
// before. It reads the articles with searchReaders goroutines, part of them at a
// time each.
func (s *Service) readBatch(ctx context.Context, group reader.Group, entries []articles.GroupArticle, part, size int, search fieldSearch) ([]string, error) {
	lines := make([]string, len(entries))
	var next, found atomic.Int64
	// A part that ends early leaves a gap. The lines after the first are dropped,
	// and their articles read again: there are few, since single articles leave none.
	var gaps sync.Mutex
	end := len(entries)
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	readPart := func(first int) error {
		if err := searchlimit.TakePlace(ctx, s.searchReading); err != nil {
			return err
		}
		defer func() { <-s.searchReading }()
		last := min(first+part, len(entries)) - 1
		for i := first; i <= last; i++ {
			if ctx.Err() != nil {
				return context.Cause(ctx)
			}
			article, err := group.Read(ctx, entries[i])
			if errors.Is(err, reader.ErrNoArticle) {
				continue // It has gone since the scan.
			}
			if err != nil {
				return err
			}
			if lines[i], err = search.line(ctx, strconv.FormatInt(entries[i].Number, 10), article); err != nil {
				return err
			}
			length := len(lines[i])
			if enough := found.Add(int64(length)) >= int64(size); enough && length > longLine && i < last {
				gaps.Lock()
				end = min(end, i+1)
				gaps.Unlock()
				return nil
			}
		}
		return nil
	}
	var running sync.WaitGroup
	for range searchReaders {
		running.Go(func() {
			for found.Load() < int64(size) {
				first := int(next.Add(int64(part))) - part
				if first >= len(entries) {
					return
				}
				// What strangers wrote must not end the daemon from here.
				if err := withoutPanic(func() error { return readPart(first) }); err != nil {
					stop(err)
					return
				}
			}
		})
	}
	running.Wait()
	err := context.Cause(ctx)
	if errors.Is(err, errSearchPanic) {
		slog.Error("a search failed", "command", "XPAT", "group", group.Name, "error", err)
	}
	return lines[:min(int(next.Load()), end)], err
}

// withoutPanic returns a panic of do as errSearchPanic.
func withoutPanic(do func() error) (err error) {
	defer func() {
		if cause := recover(); cause != nil {
			err = fmt.Errorf("%w: %v\n%s", errSearchPanic, cause, debug.Stack())
		}
	}()
	return do()
}

// fieldSearch is what an XPAT command looks for.
type fieldSearch struct {
	field   string
	pattern xpatPattern
}

// line returns the line of an article, as XHDR gives it after start, or
// nothing if the article does not match or XHDR would give none. The pattern
// may match the value as it is or decoded: newsreaders send what the reader
// typed, in UTF-8, and some search for the encoded form. The error is that of
// ctx: a header can be as long as an article, and a match of it take seconds.
func (f fieldSearch) line(ctx context.Context, start string, found reader.Article) (string, error) {
	contents := fieldContents(found, f.field)
	if contents == "" {
		return "", nil
	}
	matches := f.pattern.match(ctx, contents)
	if !matches && ctx.Err() == nil {
		decoded, differs := decodeContents(f.field, contents)
		matches = differs && f.pattern.match(ctx, decoded)
	}
	if !matches {
		return "", ctx.Err()
	}
	return fmt.Sprintf("%s %s\r\n", start, contents), nil
}

// decodeContents decodes the encoded words (RFC 2047) and the 8-bit text of
// a header, as the web newsreader does. Most have neither, which it tells
// without decoding them.
func decodeContents(field, contents string) (decoded string, differs bool) {
	if !strings.Contains(contents, "=?") && utf8.ValidString(contents) {
		return "", false
	}
	headers := articletext.Decode([]byte(field+": "+contents), "").Headers
	if len(headers) == 0 {
		return "", false
	}
	return headers[0].Value, true
}

// whileConnected calls run with a context that also ends when the client
// closes the connection. A search that finds nothing writes nothing, so it
// would not notice otherwise. Commands the client sends meanwhile stay in the
// read buffer. If they fill it, the client is no longer watched.
//
// A client can also end only its own side and still read. If endsAtEOF is false, the
// context goes on then.
func (s *nntpSession) whileConnected(ctx context.Context, endsAtEOF bool, run func(ctx context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		for {
			_, err := s.reader.Peek(s.reader.Buffered() + 1)
			if errors.Is(err, bufio.ErrBufferFull) || !endsAtEOF && errors.Is(err, io.EOF) {
				return
			}
			if err != nil {
				cancel()
				return
			}
		}
	}()
	err := run(ctx)
	// This ends the Peek. The session sets a new deadline before it reads
	// the next command.
	_ = s.conn.SetReadDeadline(time.Now())
	<-watched
	return err
}
