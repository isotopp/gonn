package adminapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"gonn/internal/admins"
	"gonn/internal/metrichistory"
)

const (
	// maxSeries and maxPoints limit what one question about the history costs: the
	// series in it, and the values of each.
	maxSeries = 50
	maxPoints = 1500
)

// errNoHistory is not a fault of the request, and not one that the next try mends.
var errNoHistory = &apiError{status: http.StatusServiceUnavailable, code: "no_history",
	text: "There is no history of the metrics at the moment. gonn has just started, or cannot open its file. The log has the reason then."}

// historyInput asks for the values of some series, up to now.
type historyInput struct {
	// Series are names as metrichistory has them. One that it does not have is no
	// error, since a new site has none, and neither has a new peer.
	Series []string `json:"series"`
	// From is the beginning in Unix seconds, or if it is negative, so many seconds
	// ago. The clock of the browser then does not matter.
	From int `json:"from"`
	// Step is how many seconds a value stands for, at least.
	Step *int `json:"step"`
}

// historyAnswer has the values of the series on a common grid of times.
type historyAnswer struct {
	// From is the time that the first values stand for, and To the present, in Unix
	// seconds. Value i stands for the time from From + i·Step on, a step long.
	From int64 `json:"from"`
	To   int64 `json:"to"`
	// Step can be longer than the one asked for: gonn has full hours only for what
	// is older than two days, and gives no more than maxPoints values.
	Step   int64           `json:"step"`
	Series []historySeries `json:"series"`
}

type historySeries struct {
	Name string `json:"name"`
	// Kind is rate, gauge or p99, and empty if there are no values.
	Kind   metrichistory.Kind   `json:"kind"`
	Values metrichistory.Values `json:"values"`
}

func getHistory(c *call, in historyInput) (any, error) {
	if len(in.Series) == 0 {
		return nil, badRequest("Name at least one series.")
	}
	if len(in.Series) > maxSeries {
		return nil, badRequest(fmt.Sprintf("These are %d series. One request can have %d.", len(in.Series), maxSeries))
	}
	const kept = int(metrichistory.Kept / time.Second)
	now := time.Now()
	from, oldest := time.Unix(int64(in.From), 0), now.Add(-metrichistory.Kept)
	if in.From < 0 {
		from = now.Add(time.Duration(max(in.From, -kept)) * time.Second)
	}
	if from.Before(oldest) {
		from = oldest
	}
	if in.From == 0 || !from.Before(now) {
		return nil, badRequest("The field \"from\" must be a time in the past in Unix seconds, or a negative number for so many seconds ago.")
	}
	step := time.Duration(0)
	if in.Step != nil {
		if *in.Step < 1 {
			return nil, badRequest("The field \"step\" must be a positive number of seconds.")
		}
		step = time.Duration(min(*in.Step, kept)) * time.Second
	}
	// The range can begin and end within a step, so it touches two more than it has.
	step = max(step, now.Sub(from)/(maxPoints-2))
	history, err := c.service.options.History(c.Context(), metrichistory.Query{Series: in.Series, From: from, To: now, Step: step})
	if errors.Is(err, metrichistory.ErrUnavailable) {
		return nil, errNoHistory
	}
	if err != nil {
		return nil, err
	}
	return onGrid(history, from, now), nil
}

// onGrid is the answer with the values in their places.
func onGrid(history metrichistory.Answer, from, to time.Time) historyAnswer {
	grid := history.OnGrid(from, to)
	answer := historyAnswer{From: grid.From, To: grid.To, Step: grid.Step, Series: make([]historySeries, len(history.Lines))}
	for i, line := range history.Lines {
		answer.Series[i] = historySeries{Name: line.Name, Kind: line.Kind, Values: grid.Values[i]}
	}
	return answer
}

// peerDirections is what the statistics say of a peer beside its numbers: whether there
// is a feed in each direction, and whether it is paused. It leaves out the addresses and
// names of logins that the action returns, since a read-only account may ask.
type peerDirections struct {
	Name string `json:"name"`
	// In is the feed from the peer, and Out the one to it.
	In  *feedState `json:"inbound"`
	Out *feedState `json:"outbound"`
}

type feedState struct {
	Paused bool `json:"paused"`
}

type peersAnswer struct {
	Peers []peerDirections `json:"peers"`
}

func getPeerDirections(c *call, _ none) (any, error) {
	data, err := c.run("peer.list")
	if err != nil {
		return nil, err
	}
	answer := peersAnswer{Peers: []peerDirections{}}
	if err := json.Unmarshal(data, &answer); err != nil {
		return nil, err
	}
	return answer, nil
}

// getStats answers with what gonn stats prints. A read-only account gets readOnlyStats.
func getStats(c *call, _ none) (any, error) {
	data, err := c.run("stats")
	if err != nil || c.Access == admins.Full {
		return data, err
	}
	var answer readOnlyStats
	if err := json.Unmarshal(data, &answer); err != nil {
		return nil, err
	}
	answer.Admission.Reason = ""
	return answer, nil
}

// readOnlyStats is what a read-only account sees of gonn stats: the numbers that its
// pages show. The action has more, such as the addresses of legacy peers, and errors with
// paths in them. What is added to it later gets out only if somebody enters it here.
type readOnlyStats struct {
	UptimeSeconds int64 `json:"uptime_seconds"`
	Admission     struct {
		State string `json:"state"`
		// Reason is left empty, since it can quote an error. The page shows the state then.
		Reason string `json:"reason"`
	} `json:"admission"`
	ArticleStore struct {
		SizeBytes *int64 `json:"size_bytes"`
	} `json:"article_store"`
	Spools []struct {
		Name string `json:"name"`
	} `json:"spools"`
	Outbound []struct {
		Name            string `json:"name"`
		Accepted        int64  `json:"accepted"`
		Refused         int64  `json:"refused"`
		Deferred        int64  `json:"deferred"`
		Waiting         *int64 `json:"waiting"`
		OpenConnections int    `json:"open_connections"`
	} `json:"outbound"`
}
