package adminapi

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/metrichistory"
	"github.com/isotopp/gonn/internal/storage"
)

const (
	gib = 1 << 30
	// step is that of storage.KeepsQuery.
	step = 10 * time.Minute
)

// past is what the history has of a metabuf: for each time between two hours ago, the
// bytes in a day and the size.
type past struct {
	from, to     float64 // Hours ago.
	perDay, size float64
}

func historyOf(now time.Time, metabufs ...[]past) metrichistory.Answer {
	answer := metrichistory.Answer{Step: step}
	for _, parts := range metabufs {
		var written, size metrichistory.Line
		for _, part := range parts {
			ago := func(hours float64) time.Time {
				return now.Add(-time.Duration(hours * float64(time.Hour))).Truncate(step)
			}
			for at := ago(part.from); at.Before(ago(part.to)); at = at.Add(step) {
				written.Points = append(written.Points, metrichistory.Point{Time: at, Value: part.perDay / 86400})
				size.Points = append(size.Points, metrichistory.Point{Time: at, Value: part.size})
			}
		}
		answer.Lines = append(answer.Lines, written, size)
	}
	return answer
}

// storageSite is a site with everything that the page of the storage can show.
func storageSite(now time.Time) (stats, rules json.RawMessage, history metrichistory.Answer) {
	const size = 100 * gib
	at := func(hours int) *storage.ArticleTimes {
		arrived := now.Add(-time.Duration(hours) * time.Hour)
		return &storage.ArticleTimes{Arrived: arrived, Posted: arrived.Add(-time.Minute)}
	}
	buffer := func(metabuf, name string, used, articles int64) storage.BufferStats {
		return storage.BufferStats{Name: name, Metabuf: metabuf, State: "active", CapacityBytes: size, UsedBytes: used, DataBytes: size - 12288, Articles: &articles, ReadyForRemoval: new(false)}
	}
	current := buffer("main", "main2", size-12288, 2_000_000)
	current.Current = true
	leaving := buffer("main", "main1", size-12288, 48211)
	leaving.State, leaving.AutoRemove = "retired", true
	empty := buffer("main", "main0", size-12288, 0)
	empty.State, empty.ReadyForRemoval = "retired", new(true)
	uncounted := buffer("fresh", "fresh", 0, 0)
	uncounted.Articles = nil
	unread := buffer("broken", "bad", gib, 5)
	unread.OldestError = "read article: input/output error"
	metabuf := func(name string, articles int64, oldest *storage.ArticleTimes, members ...string) storage.MetabufStats {
		return storage.MetabufStats{Name: name, Members: members, Articles: &articles, Oldest: oldest, Newest: at(0), CurrentMember: &members[len(members)-1], Horizon: new(int64(0))}
	}
	fresh := metabuf("fresh", 0, nil, "fresh")
	fresh.Articles, fresh.Newest = nil, nil
	broken := metabuf("broken", 5, nil, "lost", "bad")
	broken.OldestError, broken.CurrentMember, broken.CurrentMemberError = "read article: input/output error", nil, "read the turn: input/output error"
	configured := func(name, state string, auto bool) storage.ConfiguredBuffer {
		return storage.ConfiguredBuffer{Name: name, CapacityBytes: new(int64(size)), State: state, AutoRemove: auto}
	}

	marshal := func(value any) json.RawMessage {
		data, err := json.Marshal(value)
		if err != nil {
			panic(err)
		}
		return data
	}
	stats = marshal(map[string]any{
		"admission": map[string]any{"failed": []map[string]string{{"store": "articles", "error": "x"}, {"store": "cycbuff:bad", "error": "buffer write failed: input/output error"}}},
		"storage": storage.Stats{
			Metabufs: []storage.MetabufStats{
				metabuf("main", 2_048_211, at(260), "main0", "main1", "main2"), metabuf("bin", 90_000, at(20), "bin1"),
				metabuf("archive", 12, at(9000), "archive"), fresh, broken, {Name: "old", Members: []string{}, Articles: new(int64(0)), Horizon: new(int64(0))},
				metabuf("junk", 310, at(100), "junk"),
			},
			Buffers: []storage.BufferStats{
				empty, leaving, current, buffer("bin", "bin1", size/5, 90_000), buffer("archive", "archive", gib, 12), uncounted, unread,
				buffer("junk", "junk", size-12288, 310),
			},
		},
	})
	active := storage.ListedConfiguration{
		Rules: []storage.ListedRule{
			{Name: "cancels", Groups: "control.cancel", To: "trash"}, {Name: "binaries", Groups: "alt.binaries.*,!alt.binaries.test", To: "bin"},
			{Name: "history", Groups: "comp.*,de.comp.*", To: "archive"}, {Name: "default", Groups: "*", To: "main"},
		},
		Metabufs: []storage.ListedMetabuf{
			{Name: "main", Members: []string{"main0", "main1", "main2"}}, {Name: "bin", Members: []string{"bin1"}}, {Name: "archive", Members: []string{"archive"}},
			{Name: "fresh", Members: []string{"fresh"}}, {Name: "broken", Members: []string{"lost", "bad"}}, {Name: "old", Members: []string{}}, {Name: "junk", Members: []string{"junk"}},
		},
		Buffers: []storage.ConfiguredBuffer{
			configured("main0", "retired", false), configured("main1", "retired", true), configured("main2", "active", false), configured("bin1", "active", false), configured("archive", "active", false),
			configured("fresh", "active", false), configured("lost", "active", false), configured("bad", "active", false), configured("junk", "active", false),
		},
	}
	// Staged: a buffer more in bin, a new metabuf with a rule, one that goes, a rule that
	// takes more, one that goes, and one that moves to the front.
	proposed := storage.ListedConfiguration{
		Rules: []storage.ListedRule{
			{Name: "history", Groups: "comp.*,de.comp.*", To: "archive"}, {Name: "local", Groups: "local.*", To: "local"},
			{Name: "binaries", Groups: "alt.binaries.*", To: "bin"}, {Name: "default", Groups: "*", To: "main"},
		},
		Metabufs: append([]storage.ListedMetabuf{active.Metabufs[0], {Name: "bin", Members: []string{"bin1", "bin2"}}}, append(append([]storage.ListedMetabuf{}, active.Metabufs[2:5]...), active.Metabufs[6], storage.ListedMetabuf{Name: "local", Members: []string{"local"}})...),
		Buffers:  append(append([]storage.ConfiguredBuffer{}, active.Buffers...), configured("bin2", "active", false), configured("local", "active", false)),
	}
	rules = marshal(storage.RuleList{Active: active, Proposed: &proposed})

	steady := func(perDay float64) []past { return []past{{48, 0, perDay, size - 12288}} }
	history = historyOf(now, []past{{48, 3, 8 * gib, 2 * (size - 12288)}, {3, 0, 8 * gib, size - 12288}}, steady(40*gib), steady(0),
		[]past{{3, 0, gib, size - 12288}}, steady(gib), []past{{48, 0, 0, 0}}, steady(17*gib))
	return stats, rules, history
}

func TestTheAnswerForTheStorage(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		cookie := a.session(a.identity("kris"))
		stats, rules, history := storageSite(time.Now().UTC())
		var asked []string
		a.history = func(q metrichistory.Query) (metrichistory.Answer, error) {
			asked = q.Series
			return history, nil
		}
		var rulesErr error
		a.act = func(req control.Request) (control.Response, error) {
			if req.Action == "stats" {
				return control.Response{Data: stats}, nil
			}
			return control.Response{Data: rules}, rulesErr
		}
		got := a.expect(200, "", "GET", "storage", "", cookie).body
		checkExample(t, "storage.json", []byte(got))
		if len(asked) != 14 || asked[0] != `gonn_metabuf_written_bytes_total{metabuf="main"}` || asked[1] != `gonn_metabuf_size_bytes{metabuf="main"}` {
			t.Errorf("asked for %q", asked)
		}

		// The rest of the page is there without the rules, and without a history.
		rulesErr = &control.Refusal{Words: "storage-proposed.yaml must contain one storage document"}
		a.history = nil
		var answer struct {
			Metabufs   []struct{ Keeps storage.Keeps }
			Rules      *struct{}
			RulesError string `json:"rules_error"`
		}
		if err := json.Unmarshal([]byte(a.expect(200, "", "GET", "storage", "", cookie).body), &answer); err != nil {
			t.Fatal(err)
		}
		if len(answer.Metabufs) != 7 || answer.Metabufs[0].Keeps.Why != storage.KeepsNoHistory || answer.Rules != nil || !strings.Contains(answer.RulesError, "one storage document") {
			t.Errorf("without rules and history: %+v", answer)
		}
		rulesErr = errors.New("open /srv/news/storage-proposed.yaml: input/output error")
		a.expect(500, "internal", "GET", "storage", "", cookie)

		// The rules are not for a read-only account.
		before := len(a.ran())
		a.expect(403, "read_only", "GET", "storage", "", a.session(a.identity("zoe")))
		if len(a.ran()) != before {
			t.Error("an action ran for a read-only account")
		}
	})
}
