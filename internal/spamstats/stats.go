// Package spamstats counts what the spam filter finds, for the metrics, gonn stats
// and gonn spam status, and logs when a flood begins and ends.
//
// # Counts
//
// An article with several hits counts once for each check. The rules of the operator
// are one check here (spamfilter.ByRule), and each rule has a count of its own
// besides. The counts begin with the daemon and never fall. The hits of each hour of
// the last week are kept apart, and Save writes them, so they survive a restart.
//
// # Floods
//
// For the checks that count articles, all articles with one key are a flood. It
// begins with the first hit, since that is when the count passes the limit of the
// check, and ends when no hit came for the quiet time of the check. The other checks
// have no key. For them, the hits of one check on the articles of one peer or account
// are a flood, if more than plainLimit of them come within plainQuiet.
//
// A flood can invent any number of others. So the list of floods has a fixed size,
// and the one that was quiet for longest gives its place to a new one. The log gets
// at most maxLines lines in a minute for floods that begin and as many for floods
// that end, and one that says how many were left out. The end of a flood whose
// beginning was left out is not logged.
//
// Tick finds the ends, and the daemon calls it once a minute. Floods returns those that
// run. They are not saved: one that goes on after a restart begins again.
package spamstats

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamhits"
)

// Store keeps the hits of each hour over a restart: *metadata.Store implements it.
type Store interface {
	SpamHours(ctx context.Context) ([]metadata.SpamHour, error)
	// ChangeSpamHours stores the hours in changed, and deletes those that are not
	// from first to last.
	ChangeSpamHours(ctx context.Context, changed []metadata.SpamHour, first, last int64) error
}

// Stats has the counts and the floods. It can be used concurrently.
type Stats struct {
	// store is nil if nothing is saved. saving lets one Save run at a time.
	store  Store
	saving sync.Mutex

	// mu is held only for a moment, and never while something is written.
	mu sync.Mutex
	// checks has all checks and ByRule. The map does not change.
	checks   map[spamfilter.Check]*checkCounts
	peers    map[string]*counts
	rules    map[string]int64
	reported int64
	floods   floods
}

// counts are hits by their action.
type counts struct{ reported, dropped int64 }

func (c *counts) add(action spamfilter.Mode) {
	if action == spamfilter.Drop {
		c.dropped++
	} else {
		c.reported++
	}
}

func (c *counts) named(name string) counters.SpamHits {
	if c == nil {
		return counters.SpamHits{Name: name}
	}
	return counters.SpamHits{Name: name, Reported: c.reported, Dropped: c.dropped}
}

type checkCounts struct {
	counts
	hours hours
}

// New makes Stats without any count that are not saved.
func New() *Stats {
	s := &Stats{checks: map[spamfilter.Check]*checkCounts{}, peers: map[string]*counts{}, rules: map[string]int64{}, floods: newFloods()}
	for _, check := range names() {
		s.checks[check] = new(checkCounts)
	}
	return s
}

// names lists the checks in the order in which they are shown.
func names() []spamfilter.Check {
	var list []spamfilter.Check
	for _, check := range spamfilter.DefaultSettings().Checks() {
		list = append(list, check.Check)
	}
	return append(list, spamfilter.ByRule)
}

// Open reads the hits of the last week. If that fails, Stats counts all the same but
// never saves, so that it does not replace what is stored. now is the time.
func Open(ctx context.Context, store Store, now time.Time) (*Stats, error) {
	s := New()
	stored, err := store.SpamHours(ctx)
	if err != nil {
		return s, err
	}
	s.store = store
	last := hourOf(now)
	for _, hour := range stored {
		if check := s.checks[spamfilter.Check(hour.Check)]; check != nil && hour.Hour > last-week && hour.Hour <= last {
			*check.hours.at(hour.Hour) = bucket{hour: hour.Hour, hits: hour.Hits, dropped: hour.Dropped, saved: hour.Hits}
		}
	}
	return s, nil
}

// Add counts what the filter found in an article. A post that goes to a moderator
// does not count: it is checked again when it comes back.
func (s *Stats) Add(article spamhits.Article, verdict spamfilter.Verdict) {
	if len(verdict.Hits) == 0 && verdict.AcceptedBy == "" || article.Result == spamhits.Forwarded {
		return
	}
	for _, line := range s.add(article, verdict) {
		line.logBegin(article.MessageID)
	}
}

// add returns the floods that begin and are to be logged.
func (s *Stats) add(article spamhits.Article, verdict spamfilter.Verdict) (begun []flood) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if verdict.AcceptedBy != "" {
		s.rules[verdict.AcceptedBy]++
		return nil
	}
	if article.Peer != "" && !verdict.Drop {
		s.reported++
	}
	var byRules spamfilter.Hit // What all rules together did.
	for _, hit := range verdict.Hits {
		if hit.Check != spamfilter.ByRule {
			begun = s.count(article, hit, begun)
			continue
		}
		s.rules[hit.Rule]++
		if byRules.Check == "" || hit.Action == spamfilter.Drop {
			byRules = spamfilter.Hit{Check: hit.Check, Action: hit.Action}
		}
	}
	if byRules.Check != "" {
		begun = s.count(article, byRules, begun)
	}
	return begun
}

// count counts the hit of a check. It requires the lock.
func (s *Stats) count(article spamhits.Article, hit spamfilter.Hit, begun []flood) []flood {
	check := s.checks[hit.Check]
	if check == nil {
		return begun
	}
	check.add(hit.Action)
	check.hours.add(hourOf(article.At), hit.Action)
	if article.Peer != "" {
		peer := s.peers[article.Peer]
		if peer == nil {
			peer = new(counts)
			s.peers[article.Peer] = peer
		}
		peer.add(hit.Action)
	}
	if f := s.floods.add(hit, article); f != nil {
		begun = append(begun, *f)
	}
	return begun
}

// Floods returns the floods that run now, also those that the log left out, with the
// largest first. now is the time.
func (s *Stats) Floods(now time.Time) []Flood {
	s.mu.Lock()
	running := s.floods.running(now)
	s.mu.Unlock()
	slices.SortStableFunc(running, func(a, b Flood) int { return cmp.Compare(b.Articles, a.Articles) })
	return running
}

// Tick logs the floods that have ended, and how many lines were left out since the
// last call. The daemon calls it once a minute, which is the minute that the limit
// of lines is for.
func (s *Stats) Tick(now time.Time) {
	s.mu.Lock()
	ended, left := s.floods.tick(now)
	s.mu.Unlock()
	left.log()
	for _, f := range ended {
		f.logEnd()
	}
}

// Counts returns the counts since the start: those of all checks, and those of the
// peers and rules with these names, also if they have none. Others are left out,
// such as a peer that was removed.
func (s *Stats) Counts(peers, rules []string) (list counters.SpamCounts) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list.Reported = s.reported
	for _, check := range names() {
		list.Checks = append(list.Checks, s.checks[check].named(string(check)))
	}
	for _, name := range peers {
		list.Peers = append(list.Peers, s.peers[name].named(name))
	}
	for _, name := range rules {
		list.Rules = append(list.Rules, counters.SpamRuleHits{Name: name, Hits: s.rules[name]})
	}
	return list
}
