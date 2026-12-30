package adminapi

import (
	"encoding/json"
	"strconv"

	"gonn/internal/control"
)

// spamRules are the rules of the spam filter. The state of one is what the file has of
// it. Its hits change by themselves, so they are beside it, as spamRuleNow.
var spamRules = kind{name: "rule", actions: []string{"spam.rule.list"}, state: func(c *call, name string) (any, error) {
	rule, err := findSpamRule(c, name)
	if err != nil || rule == nil {
		return nil, err
	}
	return rule.spamRuleState, nil
}}

func registerSpamRules(s *Service) {
	handle(s, "GET /spam/rules", do(listSpamRules, "spam.rule.list"))
	handle(s, "GET /spam/rules/{rule}", do(getSpamRule, "spam.rule.list"))
	// It makes a rule with the mark of one that is not there. A POST would take the path
	// of the check away from a rule with that name.
	handle(s, "PUT /spam/rules/{rule}", do(putSpamRule, "spam.rule.add", "spam.rule.set", "spam.drop.plan", "spam.drop"), changes(spamRules))
	handle(s, "DELETE /spam/rules/{rule}", act("spam.rule.remove", func(c *call, _ none) []string { return []string{c.PathValue("rule")} }), changes(spamRules))
	handle(s, "POST /spam/rules/check", act("spam.rule.check", checkedRule))
	handle(s, "POST /spam/rules/try", do(tryRule, "spam.rule.try"))
}

// spamRuleState is a rule without its hits.
type spamRuleState struct {
	Name    string `json:"name"`
	Field   string `json:"field"`
	Pattern string `json:"pattern"`
	Action  string `json:"action"`
	Groups  string `json:"groups"`
	Comment string `json:"comment"`
	Until   string `json:"until"`
}

type spamRuleNow struct {
	// Over says that the last day has passed.
	Over bool  `json:"over"`
	Hits int64 `json:"hits"`
	// LastHit is null without a hit.
	LastHit json.RawMessage `json:"last_hit"`
}

type listedSpamRule struct {
	spamRuleState
	spamRuleNow
}

type spamRuleList struct {
	Rules       []listedSpamRule `json:"rules"`
	ArticlesCut int64            `json:"articles_cut"`
}

type shownSpamRule struct {
	marked
	Now spamRuleNow `json:"now"`
}

func readSpamRules(c *call) (list spamRuleList, err error) {
	data, err := c.run("spam.rule.list")
	if err != nil {
		return list, err
	}
	return list, json.Unmarshal(data, &list)
}

// findSpamRule returns a rule, or nil if there is none with the name.
func findSpamRule(c *call, name string) (*listedSpamRule, error) {
	list, err := readSpamRules(c)
	if err != nil {
		return nil, err
	}
	for i := range list.Rules {
		if list.Rules[i].Name == name {
			return &list.Rules[i], nil
		}
	}
	return nil, nil
}

func (r listedSpamRule) show() (shownSpamRule, error) {
	present, err := spamRules.mark(r.Name, r.spamRuleState)
	return shownSpamRule{present, r.spamRuleNow}, err
}

// listSpamRules answers with the rules in the order of the file.
func listSpamRules(c *call, _ none) (any, error) {
	list, err := readSpamRules(c)
	if err != nil {
		return nil, err
	}
	answer := struct {
		Rules []shownSpamRule `json:"rules"`
		// ArticlesCut counts the articles that were not tried against all rules.
		ArticlesCut int64 `json:"articles_cut"`
	}{make([]shownSpamRule, len(list.Rules)), list.ArticlesCut}
	for i, rule := range list.Rules {
		if answer.Rules[i], err = rule.show(); err != nil {
			return nil, err
		}
	}
	return answer, nil
}

func getSpamRule(c *call, _ none) (any, error) {
	rule, err := findSpamRule(c, c.PathValue("rule"))
	if err != nil {
		return nil, err
	}
	if rule == nil {
		return nil, errNotFound
	}
	return rule.show()
}

// ruleParts are all parts of a rule but its name.
type ruleParts struct {
	Field   string `json:"field"`
	Pattern string `json:"pattern"`
	Action  string `json:"action"`
	Groups  string `json:"groups"`
	Comment string `json:"comment"`
	Until   string `json:"until"`
}

// args returns the parts that differ from those of before, as the actions take them.
func (p ruleParts) args(before ruleParts) (args []string) {
	for _, part := range [][3]string{
		{"field", p.Field, before.Field}, {"pattern", p.Pattern, before.Pattern}, {"action", p.Action, before.Action},
		{"groups", p.Groups, before.Groups}, {"comment", p.Comment, before.Comment}, {"until", p.Until, before.Until},
	} {
		if part[1] != part[2] {
			args = append(args, part[0]+"="+part[1])
		}
	}
	return args
}

type savedRule struct {
	ruleParts
	agreedBuffer
}

// putSpamRule makes a rule, or changes what is different in one. So the journal has only
// that, and a command that changes another part a moment before is not undone.
func putSpamRule(c *call, in savedRule) (any, error) {
	name := c.PathValue("rule")
	rule, err := findSpamRule(c, name)
	if err != nil {
		return nil, err
	}
	action, before := "spam.rule.set", ruleParts{}
	if c.Header.Get(MarkHeader) == noMark {
		// Also if a command has made one since: then the action refuses it.
		action = "spam.rule.add"
	} else if rule != nil {
		before = ruleParts{rule.Field, rule.Pattern, rule.Action, rule.Groups, rule.Comment, rule.Until}
	}
	args := append([]string{name}, in.args(before)...)
	if in.Action == "drop" {
		if before.Action == "drop" { // As with the command, this mends a buffer that is missing.
			args = append(args, "action=drop")
		}
		return setToDrop(c, in.agreedBuffer, action, args...)
	}
	if action == "spam.rule.set" && len(args) == 1 {
		return nil, &control.Refusal{Words: "the rule " + name + " is like that already"}
	}
	return c.run(action, args...)
}

// agreedBuffer is what the user said yes to before the first drop: the size in the answer
// of GET /spam/drop, or 0 if there was no question.
type agreedBuffer struct {
	BufferBytes int64 `json:"buffer_bytes"`
}

// setToDrop runs an action that sets a check or a rule to drop, with spam.drop, which makes
// the buffer for the copies first. It refuses to make one that nobody agreed to.
func setToDrop(c *call, agreed agreedBuffer, action string, args ...string) (any, error) {
	data, err := c.run("spam.drop.plan")
	if err != nil {
		return nil, err
	}
	var plan struct {
		BufferBytes int64  `json:"buffer_bytes"`
		Question    string `json:"question"`
	}
	if err := json.Unmarshal(data, &plan); err != nil {
		return nil, err
	}
	if plan.BufferBytes != 0 && plan.BufferBytes != agreed.BufferBytes {
		return nil, &control.Refusal{Words: "nothing was changed, since this has to be asked first: " + plan.Question + "?"}
	}
	return c.run("spam.drop", append([]string{action}, args...)...)
}

// checkInput is a rule that somebody types, and the article to try it on: one that gonn
// has, or its text.
type checkInput struct {
	Name string `json:"name"`
	ruleParts
	MessageID *string `json:"message_id"`
	Article   *string `json:"article"`
}

func checkedRule(_ *call, in checkInput) []string {
	args := append([]string{"name=" + in.Name}, in.args(ruleParts{})...)
	switch {
	case in.Article != nil:
		args = append(args, "article="+*in.Article)
	case in.MessageID != nil:
		args = append(args, "id="+*in.MessageID)
	}
	return args
}

// tryInput is a rule to try on the stored articles of so many days.
type tryInput struct {
	// Rule is the rule whose form this is, or empty for a new one. It only says where to
	// go back to.
	Rule    string `json:"rule"`
	Field   string `json:"field"`
	Pattern string `json:"pattern"`
	Groups  string `json:"groups"`
	Days    int    `json:"days"`
}

// tryRule starts the try as a job. The job shows the input, since a page has to know
// which form of a rule was tried.
func tryRule(c *call, in tryInput) (any, error) {
	return c.startShowing(in, "spam.rule.try", true, "days="+strconv.Itoa(in.Days), "field="+in.Field, "pattern="+in.Pattern, "groups="+in.Groups)
}
