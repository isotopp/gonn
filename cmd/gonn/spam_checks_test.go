package main

import (
	"testing"
	"time"

	"gonn/internal/site"
	"gonn/internal/spamfilter"
	"gonn/internal/spamhits"
)

// checksDaemon has settings that differ from the defaults, one of them from a variable.
func checksDaemon() *daemon {
	s := &daemon{spamHits: spamhits.New(), env: func(name string) (string, bool) { return "20", name == "GONN_SPAM_SENDER_LIMIT" }}
	s.cfg.Spam = spamfilter.DefaultSettings()
	s.cfg.Spam.BodyLimit, s.cfg.Spam.Sender, s.cfg.Spam.Host, s.cfg.Spam.BinaryGroups = 8, spamfilter.Drop, spamfilter.Off, "local.files.*"
	return s
}

func TestTheExamplesOfTheChecks(t *testing.T) {
	t.Parallel()
	s := checksDaemon()
	settings, err := s.spamSettings(nil)
	if err != nil {
		t.Fatal(err)
	}
	checkWebExample(t, "spam-settings.json", settings)
	checkWebExample(t, "spam-drop.json", newSpamDropPlan(site.SpamBufferBytes))

	add := func(from, to int) {
		for count := from; count <= to; count++ {
			s.spamHits.Add(spamhits.Article{MessageID: "<a@x>", At: time.Now()}, []spamfilter.Hit{{Check: spamfilter.Body, Key: "k", Count: count, Limit: 8}})
		}
	}
	add(9, 48)
	add(9, 208)
	trial, err := s.trySpamLimit([]string{"spam.body-limit", "18"})
	if err != nil || trial != (spamLimitTrial{Setting: "spam.body-limit", Value: 18, Limit: 8, Hits: 240, Above: 190, Unsure: 40}) {
		t.Errorf("%+v, %v", trial, err)
	}
	trial.Value = 12 // The page asks for this one.
	checkWebExample(t, "spam-limit.json", trial)
	if other, err := s.trySpamLimit([]string{"spam.body-followup-limit", "18"}); err != nil || other.Hits != 0 || other.Limit != 10 {
		t.Errorf("follow-ups: %+v, %v", other, err)
	}
}

func TestLimitsThatAreNone(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{nil, {"spam.body-limit"}, {"spam.body-limit", "0"}, {"spam.body-limit", "-1"}, {"spam.body-limit", "x"}, {"spam.body", "5"}, {"articles.max-bytes", "5"}} {
		_, err := checksDaemon().trySpamLimit(args)
		if err == nil {
			t.Errorf("%q was taken", args)
		} else if _, ok := refusalOf(err); !ok {
			t.Errorf("%q: %v is no refusal", args, err)
		}
	}
}
