package management

import (
	"context"
	"math"
	"time"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/metrichistory"
	"github.com/isotopp/gonn/internal/peers"
)

// Overview is what the first page of the web admin interface shows below what needs
// attention: the articles of the last day, and the state of each peer. Read-only
// accounts see it, so it has no login, no address of a peer, and no text of an error.
type Overview struct {
	// Articles is nil if the history of metrics cannot be read. What needs attention
	// has an item for that, and logs the reason.
	Articles *ArticlesOfDay `json:"articles"`
	Peers    []PeerOverview `json:"peers"`
}

// ArticlesOfDay is what became of the articles of the last 24 hours. The history has
// rates for each minute, so the numbers are exact but for rounding, and up to a minute old.
type ArticlesOfDay struct {
	// Minutes is how many of the 1440 minutes are known. The numbers are those of
	// these minutes only.
	Minutes       int   `json:"minutes"`
	Accepted      int64 `json:"accepted"`
	AcceptedBytes int64 `json:"accepted_bytes"`
	Refused       int64 `json:"refused"`
	Rejected      int64 `json:"rejected"`
	Deferred      int64 `json:"deferred"`
}

// PeerOverview is the state of a peer. A direction without an agreement is null.
type PeerOverview struct {
	Name     string            `json:"name"`
	Inbound  *InboundOverview  `json:"inbound"`
	Outbound *OutboundOverview `json:"outbound"`
}

// InboundOverview is the state of the feed from a peer.
type InboundOverview struct {
	Paused bool `json:"paused"`
}

// OutboundOverview is the state of the feed to a peer.
type OutboundOverview struct {
	Paused bool `json:"paused"`
	// Waiting is the number of articles in the queue, or null if that cannot be read.
	Waiting *int64 `json:"waiting"`
	// Connections is the number of connections open now.
	Connections int `json:"connections"`
}

// overviewWait is how long the history may take to answer.
const overviewWait = 2 * time.Second

// overview returns the Overview. It reads only the counters that it needs, takes the
// daemon's mutex for a moment, and asks the history, whose Read is given, after that.
func (s *Service) overview(ctx context.Context, read func(context.Context, metrichistory.Query) (metrichistory.Answer, error)) Overview {
	var registry peers.Registry
	s.locked(func(d Daemon) { registry = d.Registry })
	out := Overview{Peers: peersOverview(registry.Entries(), s.outbound.PeerCounters)}
	ctx, cancel := context.WithTimeout(ctx, overviewWait)
	defer cancel()
	if answer, err := read(ctx, dayQuery(time.Now())); err == nil {
		articles := articlesOf(answer)
		out.Articles = &articles
	}
	return out
}

func peersOverview(entries []peers.Peer, countersOf func(string) counters.Peer) []PeerOverview {
	out := []PeerOverview{}
	for _, peer := range entries {
		overview := PeerOverview{Name: peer.Name}
		if peer.HasInbound() {
			overview.Inbound = &InboundOverview{Paused: peer.InboundPaused}
		}
		if peer.HasOutbound() {
			now := countersOf(peer.Name)
			overview.Outbound = &OutboundOverview{Paused: peer.OutboundPaused, Connections: now.Connections}
			if now.WaitingErr == nil {
				overview.Outbound.Waiting = &now.Waiting
			}
		}
		out = append(out, overview)
	}
	return out
}

// dayQuery asks for the last 24 hours, the present minute included. articlesOf knows
// the order of the series.
func dayQuery(now time.Time) metrichistory.Query {
	return metrichistory.Query{
		Series: []string{
			`gonn_articles_total{decision="accepted"}`, "gonn_accepted_bytes_total", `gonn_articles_total{decision="refused"}`,
			`gonn_articles_total{decision="rejected"}`, `gonn_articles_total{decision="deferred"}`,
		},
		From: now.Truncate(time.Minute).Add(-(24*60 - 1) * time.Minute), To: now, Step: time.Minute,
	}
}

func articlesOf(answer metrichistory.Answer) ArticlesOfDay {
	sum := func(line int) int64 {
		total := 0.0
		for _, point := range answer.Lines[line].Points {
			total += point.Value * answer.Step.Seconds()
		}
		return int64(math.Round(total))
	}
	return ArticlesOfDay{
		Minutes: len(answer.Lines[0].Points), Accepted: sum(0), AcceptedBytes: sum(1), Refused: sum(2), Rejected: sum(3), Deferred: sum(4),
	}
}
