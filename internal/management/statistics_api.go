package management

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/metrichistory"
	"github.com/isotopp/gonn/internal/peers"
)

const statisticsRoute = "/peers/api/v1/{peer}/statistics"

// PeerStatisticsView is the JSON document of a peer's statistics in the HTTPS API. All
// that is about the peer is in Peer, and all that is about the whole site in Site, so
// that a client can say whose a number is. Neither says anything of another peer by name.
type PeerStatisticsView struct {
	// Period is the one asked for, or the default.
	Period string `json:"period"`
	// From is the time that the first values stand for, and To the present, in Unix
	// seconds. Value i stands for the time from From + i·Step on, a step long.
	From int64              `json:"from"`
	To   int64              `json:"to"`
	Step int64              `json:"step"`
	Peer PeerFeedStatistics `json:"peer"`
	Site SiteFeedStatistics `json:"site"`
}

// PeerFeedStatistics are the peer's own. A direction without an agreement is null.
type PeerFeedStatistics struct {
	// Inbound is the feed from the peer. gonn has no numbers for it, only for the site.
	Inbound *InboundFeedStatistics `json:"inbound"`
	// Outbound is the feed to the peer.
	Outbound *OutboundFeedStatistics `json:"outbound"`
}

// InboundFeedStatistics is what gonn knows of the feed from a peer.
type InboundFeedStatistics struct {
	Paused bool `json:"paused"`
}

// OutboundFeedStatistics is what gonn knows of the feed to a peer: its answers in a
// second, the length of its queue, the open connections, and the time until it answers.
type OutboundFeedStatistics struct {
	Paused      bool             `json:"paused"`
	Accepted    StatisticsSeries `json:"accepted"`
	Refused     StatisticsSeries `json:"refused"`
	Deferred    StatisticsSeries `json:"deferred"`
	Waiting     StatisticsSeries `json:"waiting"`
	Connections StatisticsSeries `json:"connections"`
	RoundTrip   CommandTimes     `json:"roundTrip"`
}

// SiteFeedStatistics are the sums over all that feed the site: decisions in a second,
// bytes in a second, and the time until the site answers.
type SiteFeedStatistics struct {
	Accepted      StatisticsSeries `json:"accepted"`
	AcceptedBytes StatisticsSeries `json:"acceptedBytes"`
	Refused       StatisticsSeries `json:"refused"`
	Rejected      StatisticsSeries `json:"rejected"`
	Deferred      StatisticsSeries `json:"deferred"`
	ReplyTime     CommandTimes     `json:"replyTime"`
}

// CommandTimes has the 99th percentile of a time in seconds, for each command that
// offers or sends an article.
type CommandTimes struct {
	Check    StatisticsSeries `json:"check"`
	Takethis StatisticsSeries `json:"takethis"`
	Ihave    StatisticsSeries `json:"ihave"`
}

func (t *CommandTimes) of(command counters.Command) *StatisticsSeries {
	return [...]*StatisticsSeries{
		counters.CommandIHAVE: &t.Ihave, counters.CommandCHECK: &t.Check, counters.CommandTAKETHIS: &t.Takethis,
	}[command]
}

// StatisticsSeries is a number now and over the period.
type StatisticsSeries struct {
	// Now is null if it is not known, or if there was nothing to measure lately.
	Now *float64 `json:"now"`
	// Values has null for a time without a value, and is empty if there is none at all.
	Values metrichistory.Values `json:"values"`
}

// statisticsPeriod is how long a period is, and how long a value stands for.
type statisticsPeriod struct{ length, step time.Duration }

const defaultStatisticsPeriod = "day"

// The steps give a chart about as many values as it has room for. In 90 days, more than
// one a day would only show day and night.
var statisticsPeriods = map[string]statisticsPeriod{
	"hour":                  {time.Hour, time.Minute},
	defaultStatisticsPeriod: {24 * time.Hour, 5 * time.Minute},
	"week":                  {7 * 24 * time.Hour, time.Hour},
	"quarter":               {metrichistory.Kept, 24 * time.Hour},
}

// statisticsRecent is how old a value of the history may be that stands for the present.
const statisticsRecent = 10 * time.Minute

func (s *Service) servePeerStatistics(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("peer")
	if !peers.ValidName(name) {
		refuse(w, unknownPath)
		return
	}
	credential, ok := s.authenticateManagement(w, r, name)
	if !ok {
		return
	}
	var peer peers.Peer
	authorized := false
	s.locked(func(d Daemon) {
		var found bool
		peer, found = d.Registry.Lookup(credential.Peer)
		authorized = found && d.managementCredentialCurrent(credential)
	})
	if !authorized {
		refuse(w, unauthenticated)
		return
	}
	if r.Method != http.MethodGet {
		refuseMethod(w, "GET")
		return
	}
	period := r.URL.Query().Get("period")
	if period == "" {
		period = defaultStatisticsPeriod
	}
	if _, known := statisticsPeriods[period]; !known {
		refuse(w, badPeriod)
		return
	}
	body, err := json.Marshal(peerStatistics(r.Context(), peer, period, time.Now(), s.outbound.PeerCounters, s.metrics))
	if err != nil {
		slog.Warn("manage peer subscription", "peer", name, "error", err)
		refuse(w, failed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(append(body, '\n'))
}

// peerStatistics returns the statistics for a peer. If the history cannot be read, they
// have only what gonn knows of the present.
//
// Each series that a peer may see is named here. One that is new in the history gets out
// only if somebody adds it, and then to the part to which it belongs.
func peerStatistics(
	ctx context.Context, peer peers.Peer, period string, now time.Time,
	countersOf func(string) counters.Peer, read func(context.Context, metrichistory.Query) (metrichistory.Answer, error),
) PeerStatisticsView {
	view := PeerStatisticsView{Period: period}
	past := statisticsPast{}
	if peer.HasInbound() {
		view.Peer.Inbound = &InboundFeedStatistics{Paused: peer.InboundPaused}
	}
	if peer.HasOutbound() {
		present := countersOf(peer.Name)
		connections := float64(present.Connections)
		out := &OutboundFeedStatistics{Paused: peer.OutboundPaused}
		out.Connections.Now = &connections
		if present.WaitingErr == nil {
			waiting := float64(present.Waiting)
			out.Waiting.Now = &waiting
		}
		view.Peer.Outbound = out

		label := promLabel(peer.Name)
		own := func(into *StatisticsSeries, live bool, name string, args ...any) {
			past = append(past, pastSeries{name: fmt.Sprintf(name, args...), peer: peer.Name, live: live, into: into})
		}
		own(&out.Accepted, false, `gonn_outbound_replies_total{peer=%s,result="accepted"}`, label)
		own(&out.Refused, false, `gonn_outbound_replies_total{peer=%s,result="refused"}`, label)
		own(&out.Deferred, false, `gonn_outbound_replies_total{peer=%s,result="deferred"}`, label)
		own(&out.Waiting, true, "gonn_outbound_waiting{peer=%s}", label)
		own(&out.Connections, true, "gonn_outbound_connections{peer=%s}", label)
		for _, command := range counters.Commands {
			own(out.RoundTrip.of(command), false, "gonn_outbound_round_trip_seconds{peer=%s,command=%q}", label, command.String())
		}
	}
	site := func(into *StatisticsSeries, name string) {
		past = append(past, pastSeries{name: name, into: into})
	}
	site(&view.Site.Accepted, `gonn_articles_total{decision="accepted"}`)
	site(&view.Site.AcceptedBytes, "gonn_accepted_bytes_total")
	site(&view.Site.Refused, `gonn_articles_total{decision="refused"}`)
	site(&view.Site.Rejected, `gonn_articles_total{decision="rejected"}`)
	site(&view.Site.Deferred, `gonn_articles_total{decision="deferred"}`)
	for _, command := range counters.Commands {
		site(view.Site.ReplyTime.of(command), fmt.Sprintf("gonn_transit_reply_duration_seconds{command=%q}", command.String()))
	}
	view.From, view.To, view.Step = past.fill(ctx, statisticsPeriods[period], now, read)
	return view
}

// pastSeries is a series of the history, and where its values go.
type pastSeries struct {
	name string
	// peer is whose it is, and empty for the site's.
	peer string
	// live says that Now is known without the history.
	live bool
	into *StatisticsSeries
}

type statisticsPast []pastSeries

// fill reads the values of all series, and returns the times that they stand for.
func (p statisticsPast) fill(
	ctx context.Context, period statisticsPeriod, now time.Time, read func(context.Context, metrichistory.Query) (metrichistory.Answer, error),
) (from, to, step int64) {
	var names []string
	for _, series := range p {
		names = append(names, series.name)
	}
	begin := now.Add(-period.length)
	past, err := read(ctx, metrichistory.Query{Series: names, From: begin, To: now, Step: period.step})
	var recent metrichistory.Answer
	if err == nil {
		// The last value of a longer period can be the mean of a day.
		recent, err = read(ctx, metrichistory.Query{Series: names, From: now.Add(-statisticsRecent), To: now, Step: time.Minute})
	}
	if err != nil {
		if !errors.Is(err, metrichistory.ErrUnavailable) && ctx.Err() == nil {
			slog.Warn("read the history of metrics for a peer", "error", err)
		}
		none := metrichistory.Answer{Step: period.step}.OnGrid(begin, now)
		return none.From, none.To, none.Step
	}
	grid := past.OnGrid(begin, now)
	for i, series := range p {
		// The history gives any series that is named. This is the last look at whose it is.
		if past.Lines[i].Peer == series.peer {
			series.into.Values = grid.Values[i]
		}
		if points := recent.Lines[i].Points; !series.live && len(points) > 0 && recent.Lines[i].Peer == series.peer {
			series.into.Now = &points[len(points)-1].Value
		}
	}
	return grid.From, grid.To, grid.Step
}
