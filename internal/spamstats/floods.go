package spamstats

import (
	"container/list"
	"log/slog"
	"time"

	"gonn/internal/spamfilter"
	"gonn/internal/spamhits"
)

const (
	// maxFloods is how many floods are followed at most, with those that may become
	// one.
	maxFloods = 1000
	// maxLines is how many floods that begin are logged in a minute at most, and how
	// many that end.
	maxLines = 10
	// plainLimit is how many hits without a key are no flood yet, if they come within
	// plainQuiet. Such a flood ends when it was quiet for plainQuiet.
	plainLimit = 20
	plainQuiet = time.Hour
)

// floodID is what the hits of a flood have in common. source is empty if there is a
// key: a flood can come from several peers.
type floodID struct {
	check  spamfilter.Check
	key    string
	source spamhits.Source
}

type flood struct {
	id floodID
	// source sent the article with which the flood began.
	source spamhits.Source
	// first and last are when the first and the last article came, and articles is
	// how many did.
	first, last time.Time
	articles    int
	// count and limit are those with which it began.
	count, limit int
	// begun says that it is a flood, and logged that the log says so.
	begun, logged bool
}

// quiet is the time without a hit after which the flood has ended.
func (f *flood) quiet() time.Duration {
	if f.id.key == "" {
		return plainQuiet
	}
	return f.id.check.Quiet()
}

// floods are those that go on. The latest hit is at the front of order.
type floods struct {
	byID  map[floodID]*list.Element
	order *list.List
	// lines is how many beginnings were logged since the last tick, and left what
	// was not logged.
	lines int
	left  leftOut
}

// leftOut counts the lines that were not logged.
type leftOut struct{ begun, ended int }

func newFloods() floods {
	return floods{byID: map[floodID]*list.Element{}, order: list.New()}
}

// add counts a hit, and returns its flood if that begins and is to be logged.
func (f *floods) add(hit spamfilter.Hit, source spamhits.Source, at time.Time) *flood {
	id := floodID{check: hit.Check, key: hit.Key}
	if hit.Key == "" {
		id.source = source
	}
	place, found := f.byID[id]
	if !found {
		if len(f.byID) >= maxFloods {
			f.evict()
		}
		place = f.order.PushFront(&flood{id: id, first: at})
		f.byID[id] = place
	}
	f.order.MoveToFront(place)
	one := place.Value.(*flood)
	if !one.begun && at.Sub(one.first) > one.quiet() {
		one.first, one.articles = at, 0 // Too few came in that time.
	}
	one.last = at
	one.articles++
	if one.begun {
		return nil
	}
	count, limit := hit.Count, hit.Limit
	if hit.Key == "" {
		count, limit = one.articles, plainLimit
	}
	if count <= limit {
		return nil
	}
	one.begun, one.source, one.count, one.limit = true, source, count, limit
	if f.lines >= maxLines {
		f.left.begun++
		return nil
	}
	f.lines++
	one.logged = true
	return one
}

// evict drops the flood that was quiet for longest.
func (f *floods) evict() {
	if f.drop(f.order.Back()).logged {
		f.left.ended++
	}
}

func (f *floods) drop(place *list.Element) *flood {
	one := f.order.Remove(place).(*flood)
	delete(f.byID, one.id)
	return one
}

// tick drops the floods that have ended, and returns those to log and what was left
// out since the last tick.
func (f *floods) tick(now time.Time) (ended []*flood, left leftOut) {
	for place := f.order.Back(); place != nil; {
		next := place.Prev()
		if one := place.Value.(*flood); now.Sub(one.last) > one.quiet() {
			f.drop(place)
			switch {
			case !one.logged:
			case len(ended) < maxLines:
				ended = append(ended, one)
			default:
				f.left.ended++
			}
		}
		place = next
	}
	left, f.left, f.lines = f.left, leftOut{}, 0
	return ended, left
}

func (f *flood) logBegin(id string) {
	slog.Warn("a spam flood begins", "check", f.id.check, sender(f.source), "count", f.count, "limit", f.limit, "message-id", id)
}

func (f *flood) logEnd() {
	slog.Info("a spam flood ended", "check", f.id.check, sender(f.source), "articles", f.articles, "took", f.last.Sub(f.first).Round(time.Second))
}

func (l leftOut) log() {
	if l != (leftOut{}) {
		slog.Warn("more spam floods began or ended than the log shows", "begun", l.begun, "ended", l.ended)
	}
}

// sender names the peer or the user.
func sender(source spamhits.Source) slog.Attr {
	if source.Peer == "" {
		return slog.Group("", "user", source.Account)
	}
	return slog.Group("", "peer", source.Peer)
}
