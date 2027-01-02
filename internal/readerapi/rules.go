package readerapi

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/userdb"
)

// maxRuleGroups is the longest pattern of groups in a rule, in bytes. Each
// rule's pattern is compared with the group for each menu.
const maxRuleGroups = 500

var errTooManyRules = &apiError{code: codeTooManyRules,
	text: "You have " + strconv.Itoa(userdb.MaxRules) + " rules already. Delete one first."}

// ruleInput is the body of POST /rules and PUT /rules/{id}.
type ruleInput struct {
	Effect string `json:"effect"`
	Field  string `json:"field"`
	Value  string `json:"value"`
	Groups string `json:"groups"`
	// Expires is a time, or null or missing for a rule without an end.
	Expires *string `json:"expires"`
}

// ruleInfo is a rule in an answer.
type ruleInfo struct {
	ID      int64         `json:"id"`
	Effect  userdb.Effect `json:"effect"`
	Field   userdb.Field  `json:"field"`
	Value   string        `json:"value"`
	Groups  string        `json:"groups"`
	Expires *time.Time    `json:"expires"`
}

// ruleList is the answer to GET /rules.
type ruleList struct {
	Rules []ruleInfo `json:"rules"`
}

func describeRule(rule userdb.Rule) ruleInfo {
	info := ruleInfo{ID: rule.ID, Effect: rule.Effect, Field: rule.Field, Value: rule.Value, Groups: rule.Groups}
	if !rule.Expires.IsZero() {
		expires := rule.Expires.UTC()
		info.Expires = &expires
	}
	return info
}

// rule checks the input. What it refuses would never match anything, or
// match far more than the user means. It does not look whether the groups of
// the pattern exist, since the answer would tell of hidden ones.
func (in ruleInput) rule() (userdb.Rule, error) {
	rule := userdb.Rule{Effect: userdb.Effect(in.Effect), Field: userdb.Field(in.Field), Groups: strings.TrimSpace(in.Groups)}
	if rule.Effect != userdb.Select && rule.Effect != userdb.Hide {
		return rule, badRequest(`"effect" must be "select" or "hide".`)
	}
	var mistake string
	switch rule.Field {
	case userdb.ByThread:
		rule.Value, mistake = threadValue(in.Value), `For a thread, "value" must be a Message-ID such as <tea@example.net>.`
	case userdb.BySubject:
		rule.Value, mistake = subjectValue(in.Value), `For a subject, "value" must have more than a "Re:".`
	case userdb.ByAuthor:
		rule.Value, mistake = authorValue(in.Value), `For an author, "value" must be or have an address such as alice@example.net.`
	default:
		return rule, badRequest(`"field" must be "thread", "subject" or "author".`)
	}
	if rule.Value == "" {
		return rule, badRequest(mistake)
	}
	// The wildmat of a pattern that selects no group is empty.
	if pattern, err := groups.Compile(rule.Groups); err != nil || len(rule.Groups) > maxRuleGroups || pattern.Wildmat() == "" {
		return rule, badRequest(`"groups" must be a pattern such as *, or comp.lang.*,!comp.lang.c, of at most ` + strconv.Itoa(maxRuleGroups) + ` characters.`)
	}
	if in.Expires != nil {
		expires, err := time.Parse(time.RFC3339, *in.Expires)
		// JSON has no years beyond 9999.
		if err != nil || expires.UTC().Year() > 9999 {
			return rule, badRequest(`"expires" must be a time such as 2027-01-15T00:00:00Z, or null.`)
		}
		rule.Expires = time.Unix(expires.Unix(), 0)
		if rule.Expired(time.Now()) {
			return rule, badRequest(`"expires" is in the past.`)
		}
	}
	return rule, nil
}

func (s *service) getRules(c *call, _ none) (ruleList, error) {
	rules, err := c.DB.Rules(c.Context())
	if err != nil {
		return ruleList{}, err
	}
	list := make([]ruleInfo, len(rules))
	for i, rule := range rules {
		list[i] = describeRule(rule)
	}
	return ruleList{list}, nil
}

func (s *service) postRule(c *call, in ruleInput) (ruleInfo, error) {
	rule, err := in.rule()
	if err != nil {
		return ruleInfo{}, err
	}
	rule, err = c.DB.AddRule(c.Context(), rule)
	if errors.Is(err, userdb.ErrTooManyRules) {
		return ruleInfo{}, errTooManyRules
	} else if err != nil {
		return ruleInfo{}, err
	}
	return describeRule(rule), nil
}

func (s *service) putRule(c *call, in ruleInput) (ruleInfo, error) {
	id, err := c.ruleID()
	if err != nil {
		return ruleInfo{}, err
	}
	rule, err := in.rule()
	if err != nil {
		return ruleInfo{}, err
	}
	rule.ID = id
	if err := c.DB.ChangeRule(c.Context(), rule); err != nil {
		return ruleInfo{}, ruleError(err)
	}
	return describeRule(rule), nil
}

func (s *service) deleteRule(c *call, _ none) (nothing, error) {
	id, err := c.ruleID()
	if err != nil {
		return nothing{}, err
	}
	return nothing{}, ruleError(c.DB.RemoveRule(c.Context(), id))
}

func (c *call) ruleID() (int64, error) {
	id, err := strconv.ParseInt(c.PathValue("id"), 10, 64)
	if err != nil {
		return 0, errNotFound
	}
	return id, nil
}

func ruleError(err error) error {
	if errors.Is(err, userdb.ErrNoRule) {
		return errNotFound
	}
	return err
}
