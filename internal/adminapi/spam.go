package adminapi

import (
	"encoding/json"
	"strings"
	"time"

	"gonn/internal/admins"
)

func registerSpam(s *Service) {
	handle(s, "GET /spam", do(getSpam, "spam.status"), forReadOnly)
	registerSpamChecks(s)
}

// ruleHits begins the names of the series that have the name of a rule in them.
const ruleHits = "gonn_spam_rule_hits_total"

// hidden reports whether a read-only account may not have a series of the history.
func hidden(series string) bool { return strings.HasPrefix(series, ruleHits) }

// getSpam answers with what gonn spam status prints. A read-only account gets
// readOnlySpam.
func getSpam(c *call, _ none) (any, error) {
	data, err := c.run("spam.status")
	if err != nil || c.Access == admins.Full {
		return data, err
	}
	var answer readOnlySpam
	if err := json.Unmarshal(data, &answer); err != nil {
		return nil, err
	}
	return answer, nil
}

// readOnlySpam is what a read-only account sees of gonn spam status: the numbers, the
// modes and limits of the checks, and the names of peers, as elsewhere in the
// statistics. The action has more: the names of rules, which the operator writes and
// which can name a person or a group, the account of a reader that began a flood, and
// a pattern of groups. What is added to it later gets out only if somebody enters it
// here.
type readOnlySpam struct {
	Checks []struct {
		Check  string `json:"check"`
		Mode   string `json:"mode"`
		Limits []struct {
			Setting string `json:"setting"`
			Value   int    `json:"value"`
		} `json:"limits"`
		Hits recentHits `json:"hits"`
	} `json:"checks"`
	RuleHits        recentHits `json:"rule_hits"`
	ExemptModerated bool       `json:"exempt_moderated"`
	Floods          struct {
		Running int `json:"running"`
		// Largest have an empty peer if a reader sends the flood.
		Largest []struct {
			Check    string    `json:"check"`
			Peer     string    `json:"peer"`
			First    time.Time `json:"first"`
			Last     time.Time `json:"last"`
			Articles int       `json:"articles"`
			Dropped  int       `json:"dropped"`
			DropsNow bool      `json:"drops_now"`
			Limit    int       `json:"limit"`
		} `json:"largest"`
	} `json:"floods"`
	Rules struct {
		Total int `json:"total"`
		Over  int `json:"over"`
	} `json:"rules"`
	Peers []struct {
		Name     string `json:"name"`
		Reported int64  `json:"reported"`
		Dropped  int64  `json:"dropped"`
	} `json:"peers"`
}

type recentHits struct {
	Day         int64 `json:"last_day"`
	Week        int64 `json:"last_week"`
	DroppedDay  int64 `json:"dropped_last_day"`
	DroppedWeek int64 `json:"dropped_last_week"`
}
