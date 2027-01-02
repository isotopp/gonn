package spamhits

import (
	"fmt"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/spamfilter"
)

func TestCountAbove(t *testing.T) {
	t.Parallel()
	counted := func(check spamfilter.Check, key string, count, limit int) spamfilter.Hit {
		return spamfilter.Hit{Check: check, Key: key, Count: count, Limit: limit, Action: spamfilter.Report}
	}
	// flood enters the hits of one with this many articles.
	flood := func(l *List, check spamfilter.Check, key string, articles, limit int) {
		for count := limit + 1; count <= articles; count++ {
			add(l, noon, fmt.Sprintf("<%s-%d@x>", key, count), Source{Peer: "up"}, counted(check, key, count, limit))
		}
	}
	type limits struct{ limit, other, value int }
	for _, c := range []struct {
		name  string
		fill  func(*List)
		check spamfilter.Check
		limits
		want Above
	}{
		{"nothing", func(*List) {}, spamfilter.Sender, limits{20, 0, 30}, Above{}},
		{"above the present limit", func(l *List) { flood(l, spamfilter.Sender, "a", 50, 20); flood(l, spamfilter.Sender, "b", 25, 20) },
			spamfilter.Sender, limits{20, 0, 24}, Above{Hits: 35, Above: 27}},
		{"the present limit", func(l *List) { flood(l, spamfilter.Sender, "a", 50, 20) }, spamfilter.Sender, limits{20, 0, 20}, Above{Hits: 30, Above: 30}},
		{"below the present limit", func(l *List) { flood(l, spamfilter.Sender, "a", 50, 20) }, spamfilter.Sender, limits{20, 0, 10}, Above{Hits: 30, Above: 30, HigherLimit: true}},
		{"other checks", func(l *List) { flood(l, spamfilter.Host, "a", 50, 20) }, spamfilter.Sender, limits{20, 0, 24}, Above{}},
		{"a flood counts with its number", func(l *List) { flood(l, spamfilter.Sender, "a", 1020, 20) }, spamfilter.Sender, limits{20, 0, 120}, Above{Hits: 1000, Above: 900}},
		{"a value among those in the list", func(l *List) { flood(l, spamfilter.Sender, "a", 1020, 20) }, spamfilter.Sender, limits{20, 0, 1000}, Above{Hits: 1000, Above: 20}},
		{"a flood of a text that came before", func(l *List) {
			flood(l, spamfilter.Body, "a", 45, 5) // 40 hits, and nothing says how high they were.
			flood(l, spamfilter.Body, "a", 205, 5)
		}, spamfilter.Body, limits{5, 10, 15}, Above{Hits: 240, Above: 190, Unsure: 40}},
		{"groups are no articles", func(l *List) {
			for i := range 150 {
				add(l, noon, fmt.Sprintf("<%d@x>", i), Source{Peer: "up"}, counted(spamfilter.Crosspost, "", 15+i%10, 14))
			}
		}, spamfilter.Crosspost, limits{14, 0, 19}, Above{Hits: 150, Above: 50, Unsure: 50}},
		{"groups from a time with a lower limit", func(l *List) {
			for i := range 1100 {
				groups, limit := 6, 5
				if i >= 1000 {
					groups, limit = 25, 20
				}
				add(l, noon, fmt.Sprintf("<%d@x>", i), Source{Peer: "up"}, counted(spamfilter.Crosspost, "", groups, limit))
			}
		}, spamfilter.Crosspost, limits{20, 0, 20}, Above{Hits: 1100, Above: 100, Unsure: 1000}},
		{"a flood from a time with a lower limit", func(l *List) {
			flood(l, spamfilter.Body, "a", 15, 5) // 10 hits, none above 20.
			flood(l, spamfilter.Body, "a", 220, 20)
		}, spamfilter.Body, limits{20, 0, 20}, Above{Hits: 210, Above: 200, Unsure: 10}},
		{"follow-ups have another limit", func(l *List) { flood(l, spamfilter.Body, "a", 15, 5); flood(l, spamfilter.Body, "b", 18, 10) },
			spamfilter.Body, limits{5, 10, 12}, Above{Hits: 10, Above: 3}},
		{"the limit of follow-ups", func(l *List) { flood(l, spamfilter.Body, "a", 15, 5); flood(l, spamfilter.Body, "b", 18, 10) },
			spamfilter.Body, limits{10, 5, 12}, Above{Hits: 8, Above: 6}},
		{"both limits are the same", func(l *List) { flood(l, spamfilter.Body, "a", 15, 5); flood(l, spamfilter.Body, "b", 18, 10) },
			spamfilter.Body, limits{10, 10, 12}, Above{Hits: 18, Above: 9}},
		{"hits from before a change", func(l *List) { flood(l, spamfilter.Body, "a", 15, 5); flood(l, spamfilter.Body, "b", 18, 8) },
			spamfilter.Body, limits{8, 10, 12}, Above{Hits: 10, Above: 6, Unsure: 3}},
		{"the limit was higher", func(l *List) { flood(l, spamfilter.Sender, "a", 50, 40) }, spamfilter.Sender, limits{20, 0, 30}, Above{Hits: 10, Above: 10, HigherLimit: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := New()
			c.fill(l)
			if got := CountAbove(l.Latest(noon), c.check, c.limit, c.other, c.value); got != c.want {
				t.Errorf("%+v; want %+v", got, c.want)
			}
		})
	}
}

func TestCountAboveInAFullList(t *testing.T) {
	t.Parallel()
	l := New()
	for i := range MaxHits + 500 {
		add(l, noon.Add(time.Duration(i)*time.Millisecond), fmt.Sprintf("<%d@x>", i), Source{Peer: "up"},
			spamfilter.Hit{Check: spamfilter.Sender, Key: fmt.Sprint(i), Count: 21 + i%10, Limit: 20, Action: spamfilter.Report})
	}
	got := CountAbove(l.Latest(noon), spamfilter.Sender, 20, 0, 25)
	if want := (Above{Hits: MaxHits, Above: MaxHits / 2}); got != want {
		t.Errorf("%+v; want %+v", got, want)
	}
}
