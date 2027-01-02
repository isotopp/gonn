package attention

import (
	"encoding/json"
	"errors"
	"flag"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/handbooks"
	"github.com/isotopp/gonn/internal/headerfollow"
	"github.com/isotopp/gonn/internal/metrichistory"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamhits"
	"github.com/isotopp/gonn/internal/spamstats"
)

var update = flag.Bool("update", false, "rewrite the example answer")

var now = time.Date(2026, 12, 30, 12, 0, 20, 0, time.UTC)

const peer, buffer = "down.example", "main"

// site is a state with a history, in which a series has a value for each number of
// minutes ago. NaN is a gap.
type site struct {
	State
	history map[string]func(ago int) float64
	err     error
}

func (s *site) find() List {
	query := Query(s.State)
	answer := metrichistory.Answer{Step: time.Minute}
	for _, name := range query.Series {
		line := metrichistory.Line{Series: metrichistory.Series{Name: name}}
		if value := s.history[name]; value != nil {
			for at := query.From.Truncate(time.Minute); at.Before(query.To); at = at.Add(time.Minute) {
				if v := value(int(newestMinute(now).Sub(at) / time.Minute)); !math.IsNaN(v) {
					line.Points = append(line.Points, metrichistory.Point{Time: at, Value: v})
				}
			}
		}
		answer.Lines = append(answer.Lines, line)
	}
	return Find(s.State, answer, s.err)
}

func always(value float64) func(int) float64 { return func(int) float64 { return value } }

// lately is value in the last minutes, and before that another one.
func lately(minutes int, value, before float64) func(int) float64 {
	return func(ago int) float64 {
		if ago < minutes {
			return value
		}
		return before
	}
}

// stop is an admission that stopped for some minutes, and has gone on for others.
func stop(goesOn, stopped int) func(int) float64 {
	return func(ago int) float64 {
		if ago >= goesOn && ago < goesOn+stopped {
			return 0
		}
		return 1
	}
}

var gap = math.NaN()

// healthy is a site with a peer and a feed, for which there is nothing to do.
func healthy() *site {
	s := &site{State: State{
		Now: now, CertificateEnds: now.AddDate(0, 3, 0), MinFree: 1 << 30, Fed: true,
		Search: headerfollow.Stats{Enabled: true, State: headerfollow.Following, Lag: time.Second},
		Counters: counters.Snapshot{
			StorageFree: 100 << 30, ControlChecks: counters.ControlChecks{Ready: true},
			NNTP:   counters.NNTPConnections{Limit: 100},
			Spools: []counters.Spool{{Name: buffer}}, Peers: []counters.Peer{{Name: peer, Waiting: 3}},
		},
	}, history: map[string]func(int) float64{}}
	for _, name := range Query(s.State).Series {
		s.history[name] = always(0)
	}
	s.history[admissionSeries] = always(1)
	s.history[articles("accepted")] = always(10)
	s.history[spoolSyncs(buffer)] = always(1)
	s.history[spoolSeconds(buffer)] = always(0.01)
	s.history[replies(peer, "accepted")] = always(5)
	s.history[queued(peer)] = always(3)
	return s
}

func names(list List) []string {
	out := []string{}
	for _, item := range list.Items {
		name := item.Name
		if item.About != nil {
			name += " " + item.About.Name
		}
		out = append(out, name)
	}
	return out
}

// Each rule just below its limit, and just above it.
func TestEachItemOnBothSidesOfItsLimit(t *testing.T) {
	t.Parallel()
	accepted, rejected := articles("accepted"), articles("rejected")
	taken, refused := replies(peer, "accepted"), replies(peer, "refused")
	for _, c := range []struct {
		name, item   string // The item has the peer's or buffer's name after it.
		below, above func(*site)
	}{
		{"admission", AdmissionStopped, func(s *site) {}, func(s *site) { s.Counters.Admission.State = admissionstate.LowSpace }},
		{"admission, by share", AdmissionStopped,
			func(s *site) { s.history[admissionSeries] = func(ago int) float64 { return min(float64(ago%4), 1) } }, // 3 of 4.
			func(s *site) { s.history[admissionSeries] = func(ago int) float64 { return float64(ago % 2) } }},
		{"admission, by time", AdmissionStopped, // The minutes of one stop, which is over.
			func(s *site) { s.history[admissionSeries] = stop(3, 2) },
			func(s *site) { s.history[admissionSeries] = stop(3, 6) }},
		{"rounds", SyncStalled,
			func(s *site) { s.Counters.SyncRoundOverdue = 5*time.Minute - time.Second },
			func(s *site) { s.Counters.SyncRoundOverdue = 5 * time.Minute }},
		{"failed buffer", BufferFailed + " " + buffer,
			func(s *site) { failed(s, "metadata") }, // It stops admission, which says enough.
			func(s *site) { failed(s, "cycbuff:"+buffer) }},
		{"failed queue", QueueFailed + " " + peer, func(s *site) {}, func(s *site) { failed(s, "queue:"+peer) }},
		{"expiry", ExpiryFailed,
			func(s *site) { s.Counters.Expiries.Failed = 1 }, // A run has ended well since.
			func(s *site) { s.Counters.Expiries.LastFailed = now.Add(-40 * 24 * time.Hour) }},
		{"sessions, by share", SessionsFull,
			func(s *site) { s.history[sessionsSeries] = always(90) },
			func(s *site) { s.history[sessionsSeries] = always(91) }},
		{"sessions, by time", SessionsFull,
			func(s *site) { s.history[sessionsSeries] = lately(10, 100, 0) },
			func(s *site) { s.history[sessionsSeries] = lately(11, 100, 0) }},
		{"accepts of NNTP", AcceptFails,
			func(s *site) { s.history[nntpAcceptSeries] = lately(15, 0, 1) },
			func(s *site) { s.history[nntpAcceptSeries] = lately(14, 0, 1) }},
		{"accepts of the web", AcceptFails,
			func(s *site) { s.history[webAcceptSeries] = lately(15, 0, 1) },
			func(s *site) { s.history[webAcceptSeries] = lately(14, 0, 1) }},
		{"failed logins", ManyFailedLogins,
			func(s *site) { s.history[failedLoginsSeries] = always(200.0 / 3600) },
			func(s *site) { s.history[failedLoginsSeries] = always(201.0 / 3600) }},
		{"busy logins", LoginsFindNoPlace,
			func(s *site) { s.history[busyLoginsSeries] = lately(10, 0.1, 0) },
			func(s *site) { s.history[busyLoginsSeries] = lately(11, 0.1, 0) }},
		{"certificate", CertificateEnds,
			func(s *site) { s.CertificateEnds = now.Add(14 * 24 * time.Hour) },
			func(s *site) { s.CertificateEnds = now.Add(14*24*time.Hour - time.Second) }},
		{"feed, by time", NoArticles,
			func(s *site) { s.history[accepted] = lately(59, 0, 10) },
			func(s *site) { s.history[accepted] = lately(60, 0, 10) }},
		{"feed, by past", NoArticles, // As after a new start.
			func(s *site) { s.history[accepted] = lately(53, 0, gap) },
			func(s *site) { s.history[accepted] = lately(54, 0, gap) }},
		{"feed, by peers", NoArticles,
			func(s *site) { s.history[accepted], s.Fed = always(0), false },
			func(s *site) { s.history[accepted] = always(0) }},
		{"rejected, by share", MostlyRejected,
			func(s *site) { s.history[rejected] = always(5) },
			func(s *site) { s.history[rejected] = always(5.01) }},
		{"rejected, by rate", MostlyRejected,
			func(s *site) { s.history[accepted], s.history[rejected] = always(0.01), always(0.1) },
			func(s *site) { s.history[accepted], s.history[rejected] = always(0.01), always(0.11) }},
		{"rejected, by past", MostlyRejected,
			func(s *site) { s.history[rejected] = lately(161, 100, gap) },
			func(s *site) { s.history[rejected] = lately(162, 100, gap) }},
		{"deferred, by rate", ArticlesDeferred,
			func(s *site) { s.history[articles("deferred")] = always(1) },
			func(s *site) { s.history[articles("deferred")] = always(1.01) }},
		{"deferred, by time", ArticlesDeferred,
			func(s *site) { s.history[articles("deferred")] = lately(15, 1.01, 0) },
			func(s *site) { s.history[articles("deferred")] = lately(30, 1.01, 0) }},
		{"free space", FreeSpaceLow,
			func(s *site) { s.Counters.StorageFree = 2 << 30 },
			func(s *site) { s.Counters.StorageFree = 2<<30 - 1 }},
		{"free space without a minimum", FreeSpaceLow,
			func(s *site) { s.MinFree, s.Counters.StorageFree = 0, 20<<20 },
			func(s *site) { s.MinFree, s.Counters.StorageFree = 0, 20<<20-1 }},
		{"writer", WriterBusy,
			func(s *site) { s.history[busySeries] = always(0.8) },
			func(s *site) { s.history[busySeries] = always(0.81) }},
		{"writer, by time", WriterBusy,
			func(s *site) { s.history[busySeries] = lately(30, 0.81, 0) },
			func(s *site) { s.history[busySeries] = lately(40, 0.81, 0) }},
		{"compaction, by size", CompactionBehind,
			func(s *site) { s.history[debtSeries] = func(ago int) float64 { return 1e9 - float64(ago) } },
			func(s *site) { s.history[debtSeries] = func(ago int) float64 { return 1.1e9 - float64(ago) } }},
		{"compaction, by growth", CompactionBehind,
			func(s *site) { s.history[debtSeries] = always(2e9) },
			func(s *site) { // With the gaps of a busy store.
				s.history[debtSeries] = func(ago int) float64 {
					if ago%5 > 2 {
						return gap
					}
					return 2e9 - float64(ago)
				}
			}},
		{"syncs", SlowSyncs + " " + buffer,
			func(s *site) { s.history[spoolSeconds(buffer)] = always(0.5) },
			func(s *site) { s.history[spoolSeconds(buffer)] = always(0.51) }},
		{"syncs, without any", SlowSyncs + " " + buffer,
			func(s *site) { s.history[spoolSyncs(buffer)], s.history[spoolSeconds(buffer)] = always(0), always(0) },
			func(s *site) {
				s.history[spoolSyncs(buffer)], s.history[spoolSeconds(buffer)] = always(0.1), always(0.06)
			}},
		{"syncs of a database", SlowSyncs + " articles",
			func(s *site) {
				s.history[databaseSyncs("articles")], s.history[databaseSeconds("articles")] = always(1), always(0.5)
			},
			func(s *site) {
				s.history[databaseSyncs("articles")], s.history[databaseSeconds("articles")] = always(1), always(0.51)
			}},
		{"mail", ModeratorMailFails,
			func(s *site) { s.history[mailSeries] = lately(60, 0, 1) },
			func(s *site) { s.history[mailSeries] = lately(59, 0, 1) }},
		{"signatures", ControlChecksOff,
			func(s *site) { s.Counters.ControlChecks.Ready, s.ControlChecksOff = false, true },
			func(s *site) { s.Counters.ControlChecks.Ready = false }},
		{"web reader", WebReaderFails,
			func(s *site) { s.history[webReaderSeries] = lately(60, 0, 1) },
			func(s *site) { s.history[webReaderSeries] = lately(59, 0, 1) }},
		{"search, by lag", SearchBehind,
			func(s *site) { s.Search.Lag, s.history[lagSeries] = 600*time.Second, always(600) },
			func(s *site) { s.Search.Lag, s.history[lagSeries] = 601*time.Second, always(601) }},
		{"search, by time", SearchBehind,
			func(s *site) { s.Search.Lag, s.history[lagSeries] = time.Hour, lately(15, 3600, 1) },
			func(s *site) { s.Search.Lag, s.history[lagSeries] = time.Hour, lately(16, 3600, 1) }},
		{"search, the first file", SearchBehind,
			func(s *site) {
				s.Search.State, s.Search.Lag, s.history[lagSeries] = headerfollow.Rebuilding, time.Hour, always(3600)
			},
			func(s *site) {
				s.Search.State, s.Search.Lag, s.history[lagSeries] = headerfollow.Failed, time.Hour, always(3600)
			}},
		{"search, damaged", SearchDamaged, func(s *site) { s.Search.Enabled, s.Search.File.DamagedBlocks = false, 1 }, func(s *site) { s.Search.File.DamagedBlocks = 1 }},
		{"stuck, by time", PeerTakesNothing + " " + peer,
			func(s *site) { s.history[taken] = lately(59, 0, 5) },
			func(s *site) { s.history[taken] = lately(60, 0, 5) }},
		{"stuck, by queue", PeerTakesNothing + " " + peer,
			func(s *site) { s.history[taken], s.history[queued(peer)] = always(0), lately(30, 3, 0) },
			func(s *site) { s.history[taken], s.history[queued(peer)] = always(0), lately(31, 3, 0) }},
		{"queue, by length", LongQueue + " " + peer,
			func(s *site) { s.Counters.Peers[0].Waiting, s.history[queued(peer)] = 10_000, always(10_000) },
			func(s *site) { s.Counters.Peers[0].Waiting, s.history[queued(peer)] = 10_001, always(10_001) }},
		{"queue, by time", LongQueue + " " + peer,
			func(s *site) { s.Counters.Peers[0].Waiting, s.history[queued(peer)] = 20_000, lately(30, 20_000, 0) },
			func(s *site) { s.Counters.Peers[0].Waiting, s.history[queued(peer)] = 20_000, lately(31, 20_000, 0) }},
		{"refusals", PeerRefusesAll + " " + peer,
			func(s *site) { s.history[refused], s.history[taken] = always(5), lately(179, 0, 1) },
			func(s *site) { s.history[refused], s.history[taken] = always(5), lately(180, 0, 1) }},
		{"expired", ArticlesLost + " " + peer,
			func(s *site) { s.history[lossesOf(peer)[0]] = lately(15, 0, 1) },
			func(s *site) { s.history[lossesOf(peer)[0]] = lately(14, 0, 1) }},
		{"cannot be forwarded", ArticlesLost + " " + peer,
			func(s *site) { s.history[lossesOf(peer)[2]] = always(0) },
			func(s *site) { s.history[lossesOf(peer)[2]] = always(1) }},
		{"not queued", ArticlesNotQueued + " " + peer,
			func(s *site) { s.history[notQueued(peer)] = lately(15, 0, 1) },
			func(s *site) { s.history[notQueued(peer)] = lately(14, 0, 1) }},
		{"control messages", ControlsWait, func(s *site) {}, func(s *site) { s.Controls = 1 }},
		{"unknown groups", UnknownGroupsWait, func(s *site) {}, func(s *site) { s.Counters.Proposals = 1 }},
		{"spam filter", SpamFilterFails,
			func(s *site) { s.history[spamErrorsSeries] = lately(60, 0, 1) },
			func(s *site) { s.history[spamErrorsSeries] = lately(59, 0, 1) }},
		{"flood", SpamFlood, func(s *site) {}, func(s *site) { s.Floods = []spamstats.Flood{{Check: spamfilter.Body, Articles: 7}} }},
		{"drops without copies", SpamWithoutCopies, func(s *site) {}, func(s *site) { s.DropsWithoutCopies = true }},
		{"rules", SpamRulesOver, func(s *site) {}, func(s *site) { s.SpamRulesOver = 1 }},
		{"history", HistoryUnreadable, func(s *site) {}, func(s *site) { s.err = errDisk }},
		{"free space, error", FreeSpaceUnreadable, func(s *site) {}, func(s *site) { s.Counters.StorageFreeErr, s.Counters.StorageFree = errDisk, 0 }},
		{"queue, error", QueueUnreadable + " " + peer, func(s *site) {}, func(s *site) { s.Counters.Peers[0].WaitingErr = errDisk }},
		{"search, error", SearchUnreadable, func(s *site) {}, func(s *site) { s.SearchErr = errDisk }},
		{"control messages, error", ControlsUnreadable, func(s *site) {}, func(s *site) { s.ControlsErr = errDisk }},
		{"unknown groups, error", UnknownUnreadable, func(s *site) {}, func(s *site) { s.Counters.ProposalsErr = errDisk }},
	} {
		below, above := healthy(), healthy()
		c.below(below)
		c.above(above)
		if got := names(below.find()); len(got) != 0 {
			t.Errorf("%s, below: %q", c.name, got)
		}
		if got := names(above.find()); !slices.Equal(got, []string{c.item}) {
			t.Errorf("%s, above: %q; want %s", c.name, got, c.item)
		}
	}
}

func failed(s *site, store string) {
	s.Counters.Admission.Failed = []admissionstate.FailedStore{{Store: store, Err: errDisk}}
}

var errDisk = errors.New("read /var/lib/gonn/storage: input/output error")

// A site that was just made has no history, no peer and no article.
func TestANewSiteNeedsOnlyWhatIsTrue(t *testing.T) {
	t.Parallel()
	s := &site{State: State{
		Now: now, CertificateEnds: now.AddDate(1, 0, 0), MinFree: 1 << 30,
		Counters: counters.Snapshot{StorageFree: 100 << 30, ControlChecks: counters.ControlChecks{Ready: true}, Spools: []counters.Spool{{Name: buffer}}},
	}}
	if got := s.find(); got.Items == nil || len(got.Items) != 0 {
		t.Errorf("at the start: %+v", got)
	}
	// Idle for hours, also with a peer that has sent nothing yet.
	s.history = map[string]func(int) float64{}
	for _, name := range Query(s.State).Series {
		s.history[name] = always(0)
	}
	s.history[admissionSeries] = always(1)
	if got := names(s.find()); len(got) != 0 {
		t.Errorf("idle: %q", got)
	}
	s.Fed = true
	if got := names(s.find()); !slices.Equal(got, []string{NoArticles}) {
		t.Errorf("idle with a peer: %q", got)
	}
}

// A restart leaves a gap, which neither hides what goes on nor makes it up.
func TestAGapInTheHistory(t *testing.T) {
	t.Parallel()
	gapped := func(from, until int, value float64) func(int) float64 {
		return func(ago int) float64 {
			if ago >= from && ago < until {
				return gap
			}
			return value
		}
	}
	s := healthy()
	s.history[articles("accepted")] = gapped(20, 23, 0)
	if got := names(s.find()); !slices.Equal(got, []string{NoArticles}) {
		t.Errorf("a short gap: %q", got)
	}
	s.history[articles("accepted")] = gapped(5, 40, 0)
	if got := names(s.find()); len(got) != 0 {
		t.Errorf("most is not known: %q", got)
	}
}

func TestAPausedPeerIsSaidToBePaused(t *testing.T) {
	t.Parallel()
	s := healthy()
	s.history[replies(peer, "accepted")] = always(0)
	s.Paused = map[string]bool{peer: true}
	if got := s.find().Items; len(got) != 1 || !strings.Contains(got[0].Text, "You have paused this feed.") {
		t.Errorf("%+v", got)
	}
}

// A flood says whether its articles get through, and never which reader sends them.
func TestTheTextOfFloods(t *testing.T) {
	t.Parallel()
	open, dropped := spamstats.Flood{Check: spamfilter.Body, Articles: 31}, spamstats.Flood{
		Check: spamfilter.Sender, Source: spamhits.Source{Account: "joe"}, Articles: 7, DropsNow: true}
	for _, c := range []struct {
		floods []spamstats.Flood
		want   string
	}{
		{[]spamstats.Flood{open}, "A flood of spam runs. It has 31 articles so far, found by the check body. Its articles get into the groups."},
		{[]spamstats.Flood{dropped}, "A flood of spam runs. It has 7 articles so far, found by the check sender. gonn drops its articles. Look whether they are spam, since nobody else learns of it."},
		{[]spamstats.Flood{{Check: spamfilter.ByRule, Articles: 21}}, "A flood of spam runs. It has 21 articles so far, found by a rule. Its articles get into the groups."},
		{[]spamstats.Flood{open, open}, "2 floods of spam run. The largest has 31 articles so far, found by the check body. Their articles get into the groups."},
		{[]spamstats.Flood{open, dropped, dropped}, "3 floods of spam run. The largest has 31 articles so far, found by the check body. The articles of 1 of them get into the groups, and gonn drops the others."},
		{[]spamstats.Flood{dropped, dropped}, "2 floods of spam run. The largest has 7 articles so far, found by the check sender. gonn drops their articles. Look whether they are spam, since nobody else learns of it."},
	} {
		s := healthy()
		s.Floods = c.floods
		if got := s.find().Items; len(got) != 1 || got[0].Text != c.want {
			t.Errorf("%+v; want %s", got, c.want)
		}
	}
}

// After a stop for lack of space, more than disk.min-free may be free, and gonn still
// waits. So the text has the free space, and the size at which gonn goes on.
func TestTheTextOfLowSpace(t *testing.T) {
	t.Parallel()
	s := healthy()
	s.Counters.Admission = admissionstate.Snapshot{State: admissionstate.LowSpace, Reason: "low free space: /srv has 1.1 GiB free, gonn goes on at 1.5 GiB",
		Free: 1100 << 20, Enough: 1536 << 20}
	const want = "gonn takes no articles and no posts. There is too little free space on the disk: 1.1 GiB. gonn goes on by itself at 1.5 GiB, which is a little more than disk.min-free."
	if got := s.find().Items; len(got) == 0 || got[0].Text != want {
		t.Errorf("%+v; want %s", got, want)
	}
}

// broken has all items. They come from two sites, since what cannot be read has no
// other item.
func broken() List {
	bad := healthy()
	bad.Counters.Admission = admissionstate.Snapshot{State: admissionstate.Failed, Reason: errDisk.Error(),
		Failed: []admissionstate.FailedStore{{Store: "articles", Err: errDisk}, {Store: "cycbuff:" + buffer, Err: errDisk}, {Store: "queue:" + peer, Err: errDisk}}}
	bad.Counters.SyncRoundOverdue = 7 * time.Minute
	bad.Counters.Expiries.LastFailed = now.Add(-9 * time.Hour)
	bad.history[sessionsSeries], bad.history[nntpAcceptSeries] = always(98), always(1)
	bad.history[failedLoginsSeries], bad.history[busyLoginsSeries] = always(1), always(1)
	bad.CertificateEnds = now.Add(-time.Hour)
	bad.Counters.StorageFree = 1500 << 20
	bad.Counters.ControlChecks.Reason = errDisk.Error()
	bad.Counters.ControlChecks.Ready = false
	bad.Counters.Proposals, bad.Controls = 12, 1
	bad.Search.Lag = 42 * time.Minute
	bad.Search.File.DamagedBlocks = 3
	bad.history[lagSeries] = always(42 * 60)
	bad.history[articles("accepted")] = always(0)
	bad.history[articles("rejected")] = always(1)
	bad.history[articles("deferred")] = always(2)
	bad.history[busySeries] = always(0.95)
	bad.history[debtSeries] = func(ago int) float64 { return 2e9 - float64(ago) }
	bad.history[spoolSeconds(buffer)] = always(0.7)
	bad.history[mailSeries], bad.history[webReaderSeries] = always(1), always(1)
	bad.history[spamErrorsSeries] = always(1)
	bad.Floods, bad.SpamRulesOver = []spamstats.Flood{
		{Check: spamfilter.Sender, Source: spamhits.Source{Account: "joe"}, Articles: 1240, DropsNow: true},
		{Check: spamfilter.Body, Source: spamhits.Source{Peer: peer}, Articles: 31},
	}, 2
	bad.DropsWithoutCopies = true
	const refuses = "full.example"
	bad.Counters.Peers = []counters.Peer{{Name: refuses}, {Name: peer, Waiting: 20_000}}
	bad.history[queued(peer)] = always(20_000)
	bad.history[replies(peer, "accepted")] = always(0)
	bad.history[replies(refuses, "accepted")], bad.history[replies(refuses, "refused")] = always(0), always(1)
	bad.history[notQueued(peer)], bad.history[lossesOf(peer)[1]] = always(1), always(1)

	blind := healthy()
	blind.err, blind.SearchErr, blind.ControlsErr = errDisk, errDisk, errDisk
	blind.Counters.StorageFreeErr, blind.Counters.ProposalsErr, blind.Counters.Peers[0].WaitingErr = errDisk, errDisk, errDisk

	list := bad.find()
	rest := blind.find().Items
	at := slices.IndexFunc(list.Items, func(item Item) bool { return item.Severity == Notice })
	list.Items = slices.Insert(list.Items, at, rest...)
	return list
}

// The example that the tests of the app use has all items as Find makes them. Run
// this test with -update after a change.
func TestTheExampleForTheApp(t *testing.T) {
	t.Parallel()
	got, err := json.MarshalIndent(broken(), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	const path = "../adminapi/examples/attention.json"
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("%s differs; run the test with -update. The code makes:\n%s", path, got)
	}
}

// All items at once: each is there, in the order of the table, with a page of the app
// and a chapter that exists. No text of an error is in any.
func TestTheWholeList(t *testing.T) {
	t.Parallel()
	pages, err := handbooks.Render(handbooks.Published, "")
	if err != nil {
		t.Fatal(err)
	}
	list := broken()
	var got, want []string
	for _, item := range list.Items {
		got = append(got, item.Name)
		if !slices.Contains([]string{"", "feed", "peers", "storage", "readers", "searches", "spam", "control-messages", "unknown", "spam/rules", "spam/checks"}, item.Page) {
			t.Errorf("%s has the page %q", item.Name, item.Page)
		}
		path, heading, _ := strings.Cut(item.Chapter, "#")
		if page, found := pages[path]; !found || !strings.Contains(string(page.Body), `id="`+heading+`"`) {
			t.Errorf("%s has the chapter %s, which does not exist", item.Name, item.Chapter)
		}
		if strings.Contains(item.Text, "/var/lib") || strings.Contains(item.Text, "input/output") || strings.Contains(item.Text, "%!") {
			t.Errorf("%s: %s", item.Name, item.Text)
		}
	}
	for _, severity := range severities {
		for _, kind := range kinds {
			if kind.name == CertificateEnds {
				kind.severity = Urgent // It has ended.
			}
			if kind.severity == severity {
				want = append(want, kind.name)
			}
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the items\n%q; want\n%q", got, want)
	}
}

// A read-only account sees the same items, without the way to a page that it cannot
// open. Others who get the same list keep it.
func TestTheListForReadOnlyAccounts(t *testing.T) {
	t.Parallel()
	list := broken()
	forAll := list.ForReadOnly()
	if len(forAll.Items) != len(list.Items) || forAll.Items == nil || (List{Items: []Item{}}).ForReadOnly().Items == nil {
		t.Fatalf("%d items of %d", len(forAll.Items), len(list.Items))
	}
	for i, item := range list.Items {
		want := item
		if page, full := map[string]string{ControlsWait: "control-messages", UnknownGroupsWait: "unknown", SpamRulesOver: "spam/rules", SpamWithoutCopies: "spam/checks"}[item.Name]; full {
			if item.Page != page {
				t.Errorf("%s has the page %q", item.Name, item.Page)
			}
			want.Page = map[string]string{SpamRulesOver: "spam", SpamWithoutCopies: "spam"}[item.Name]
		}
		if forAll.Items[i] != want {
			t.Errorf("%+v; want %+v", forAll.Items[i], want)
		}
	}
}
