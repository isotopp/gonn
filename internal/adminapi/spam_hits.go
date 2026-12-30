package adminapi

import "strconv"

// The calls for the hits of the spam filter only read. The daemon puts the hits of a
// flood together, and makes an article text that is safe to show: these pass on what
// it answers. All of it is JSON, and the app shows it as text.

func registerSpamHits(s *Service) {
	handle(s, "GET /spam/hits", act("spam.find", hitArguments))
	// The Message-ID is in the query, since it can have a slash in it, and /spam/{…}/…
	// is for the checks.
	handle(s, "GET /spam/article", act("spam.view", func(_ *call, in wantedArticle) []string { return []string{in.ID} }))
}

type wantedArticle struct {
	ID string `json:"id"` // A Message-ID with its angle brackets.
}

// hitFilter says which hits a page has.
type hitFilter struct {
	Check   string `json:"check"` // Or the word rule, for all rules.
	Rule    string `json:"rule"`
	Peer    string `json:"peer"`
	Account string `json:"account"`
	Action  string `json:"action"` // report or drop.
	// Until and Next are from the page before.
	Until int `json:"until"`
	Next  int `json:"next"`
	// Open is a hit in the row that comes with all of its hits.
	Open int `json:"open"`
}

// hitArguments names each value, so that none can be taken for another argument.
func hitArguments(_ *call, in hitFilter) []string {
	number := func(value int) string {
		if value == 0 {
			return ""
		}
		return strconv.Itoa(value)
	}
	args := []string{}
	for _, field := range [][2]string{
		{"check", in.Check}, {"rule", in.Rule}, {"peer", in.Peer}, {"account", in.Account}, {"action", in.Action},
		{"until", number(in.Until)}, {"next", number(in.Next)}, {"open", number(in.Open)},
	} {
		if field[1] != "" {
			args = append(args, field[0]+"="+field[1])
		}
	}
	return args
}
