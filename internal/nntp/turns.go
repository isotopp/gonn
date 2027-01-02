package nntp

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/searchlimit"
)

// freeArticles is how many articles of a range HDR, XHDR, OVER, XOVER and
// LISTGROUP read without waiting for others. A newsreader that opens a group with
// up to as many never waits. NEWNEWS reads one page of history without waiting.
const freeArticles = newnewsPage

// shortOutput is how many bytes of lines a short command collects before it
// writes them.
const shortOutput = 4 << 10

// turns are those of one long command. It reads some articles or a page of
// history, gives others the turn while it sends the lines, and waits for its next
// one: so the client decides how long only its own command takes, and one account
// reads in one of its sessions at a time. A nil turns is for a short command, which
// does not wait.
type turns struct {
	search *searchlimit.Search
	// reading are the places of the goroutines that read articles for readers,
	// which XPAT takes, too.
	reading chan struct{}
	taken   bool
}

// inTurns calls run once the account of the session has a turn. The error is
// searchlimit.ErrTooMany if that takes too long; the session can go on then.
func (s *nntpSession) inTurns(ctx context.Context, run func(ctx context.Context, turns *turns) error) error {
	// A client that has gone is noticed at the first lines it gets.
	return s.whileConnected(ctx, false, func(ctx context.Context) error {
		search, err := s.service.searches.Begin(ctx, searchlimit.Ranges, s.readerIdentity.AccountID())
		if err != nil {
			return err
		}
		defer search.End()
		turns := &turns{search: search, reading: s.service.searchReading}
		defer turns.give()
		return run(ctx, turns)
	})
}

// take waits for the next turn, unless the command has it.
func (t *turns) take(ctx context.Context) error {
	if t == nil || t.taken {
		return nil
	}
	if err := t.search.Resume(ctx); err != nil {
		return err
	}
	if err := searchlimit.TakePlace(ctx, t.reading); err != nil {
		return err
	}
	t.taken = true
	return nil
}

// give gives the turn to others.
func (t *turns) give() {
	if t != nil && t.taken {
		<-t.reading
		t.search.Yield()
		t.taken = false
	}
}

// rangeLines says what a command writes for the articles of a range.
type rangeLines struct {
	follow func() error // Sends the reply before the lines.
	// line appends the line of an article. It may append none.
	line func(output *bytes.Buffer, entry articles.GroupArticle, found reader.Article) error
}

// writeRange answers with the lines of the articles in a range of the group, if
// there are any, without the end of the block. It reports whether it has sent the
// reply before them. A range of more than freeArticles articles takes turns.
func (s *nntpSession) writeRange(ctx context.Context, group reader.Group, numbers readerRange, lines rangeLines) (started bool, err error) {
	long, err := longRange(ctx, group, numbers)
	if err != nil {
		return false, err
	}
	if !long {
		return s.writeArticles(ctx, nil, group, numbers, lines)
	}
	err = s.inTurns(ctx, func(ctx context.Context, turns *turns) (err error) {
		started, err = s.writeArticles(ctx, turns, group, numbers, lines)
		return err
	})
	return started, err
}

// longRange reports whether the range has more than freeArticles articles. It
// counts them, since a range may name many more numbers than there are articles.
func longRange(ctx context.Context, group reader.Group, numbers readerRange) (bool, error) {
	if numbers.last-numbers.first < freeArticles {
		return false, nil
	}
	enough := errors.New("enough")
	count := 0
	err := group.Walk(ctx, numbers.first, numbers.last, func(articles.GroupArticle) error {
		if count++; count > freeArticles {
			return enough
		}
		return nil
	})
	if errors.Is(err, enough) {
		return true, nil
	}
	return false, err
}

// writeArticles collects lines during a turn, and writes them after it: those of
// searchBatch articles, or searchOutput bytes. Without turns it sends the reply at
// the first article, and writes more often.
func (s *nntpSession) writeArticles(ctx context.Context, turns *turns, group reader.Group, numbers readerRange, lines rangeLines) (started bool, err error) {
	var output bytes.Buffer
	most := searchOutput
	if turns == nil {
		most = shortOutput
	}
	follow := func() error {
		if started {
			return nil
		}
		started = true
		return lines.follow()
	}
	read, found := 0, false
	write := func() error {
		turns.give()
		if !found {
			return nil
		}
		if err := follow(); err != nil {
			return err
		}
		block := s.block()
		if _, err := output.WriteTo(block); err != nil {
			return err
		}
		return block.Flush()
	}
	err = group.Walk(ctx, numbers.first, numbers.last, func(entry articles.GroupArticle) error {
		if err := turns.take(ctx); err != nil {
			return err
		}
		article, err := group.Read(ctx, entry)
		if err != nil && !errors.Is(err, reader.ErrNoArticle) {
			return err
		}
		if err == nil { // Else it has gone since the scan.
			found = true
			if turns == nil {
				if err := follow(); err != nil {
					return err
				}
			}
			if err := lines.line(&output, entry, article); err != nil {
				return err
			}
		}
		if read++; read%searchBatch != 0 && output.Len() < most {
			return nil
		}
		return write()
	})
	if err != nil {
		return started, err
	}
	return started || found, write()
}

// writeNumbers answers LISTGROUP with the numbers of the articles in a range of a
// group of count articles, after the reply that follow sends. It reports whether it
// has sent that. More than freeArticles numbers take turns, of searchBatch each.
func (s *nntpSession) writeNumbers(ctx context.Context, group reader.Group, numbers readerRange, count int64, follow func() error) (started bool, err error) {
	write := func(ctx context.Context, turns *turns) error {
		turnOver := errors.New("the turn is over")
		var output bytes.Buffer
		block := s.block()
		for done := false; !done; {
			if err := turns.take(ctx); err != nil {
				return err
			}
			listed := 0
			err := group.Walk(ctx, numbers.first, numbers.last, func(entry articles.GroupArticle) error {
				fmt.Fprintf(&output, "%d\r\n", entry.Number)
				numbers.first = entry.Number + 1
				if listed++; listed == searchBatch {
					return turnOver
				}
				return nil
			})
			turns.give()
			if done = err == nil; !done && !errors.Is(err, turnOver) {
				return err
			}
			if !started {
				started = true
				if err := follow(); err != nil {
					return err
				}
			}
			if _, err := output.WriteTo(block); err != nil {
				return err
			}
		}
		return finishReaderBlock(block)
	}
	// Most groups are small, which their count tells without a look at the range.
	long := false
	if count > freeArticles {
		if long, err = longRange(ctx, group, numbers); err != nil {
			return false, err
		}
	}
	if long {
		err = s.inTurns(ctx, write)
	} else {
		err = write(ctx, nil)
	}
	return started, err
}

// tooManyLarge answers a long command that got no turn.
func (s *nntpSession) tooManyLarge() error {
	return s.unable(counters.ReaderBusy, 403, "Too many large requests at once; try again later")
}
