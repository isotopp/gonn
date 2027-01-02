package main

import (
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/spamdesk"
)

func TestTheArgumentsOfTheHits(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		args  []string
		want  spamdesk.Question
		place spamdesk.Place
		error string
	}{
		{args: nil},
		{args: []string{"check=rule"}, want: spamdesk.Question{Check: "rule"}},
		{args: []string{"rule=a=b"}, want: spamdesk.Question{Rule: "a=b"}}, // The value is not another argument.
		{args: []string{"peer=upstream", "action=report"}, want: spamdesk.Question{Peer: "upstream", Action: "report"}},
		{args: []string{"account=alice", "check="}, want: spamdesk.Question{Account: "alice"}},
		{args: []string{"account=limit=5"}, want: spamdesk.Question{Account: "limit=5"}},
		{args: []string{"until=2", "next=1", "open=3"}, want: spamdesk.Question{Until: 2}, place: spamdesk.Place{Next: 1, Open: 3}},
		{args: []string{"check=other"}, error: "is not a check"},
		{args: []string{"action=accept"}, error: "the action must be report or drop"},
		{args: []string{"until=-1"}, error: "until must be 0 or more"},
		{args: []string{"open=x"}, error: "open must be 0 or more"},
		{args: []string{"limit=0"}, error: `find takes no "limit"`},
	} {
		question, place, err := readHitQuestion(c.args)
		switch {
		case err != nil:
			if c.error == "" || !strings.Contains(err.Error(), c.error) {
				t.Errorf("%q: %v", c.args, err)
			}
		case c.error != "" || question != c.want || place != c.place:
			t.Errorf("%q: %+v and %+v; want %+v and %+v", c.args, question, place, c.want, c.place)
		}
	}
	for want, args := range map[string][]string{
		"--limit must be 0 or more": {"limit=-1"}, "--rule needs a name": {"rule="}, "is not a check": {"check="}, `list takes no "action"`: {"action=drop"},
	} {
		if _, err := (&daemon{}).listSpamHits(t.Context(), args); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v; want %q", args, err, want)
		}
	}
}
