package management

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/headerfile"
	"github.com/isotopp/gonn/internal/headerfollow"
)

func searchFixture() headerfollow.Stats {
	return headerfollow.Stats{
		Enabled: true, State: headerfollow.Paused, Reason: "low free\nspace", Complete: true,
		File: headerfile.Stats{
			Rows: 5000, Bytes: 524288, Segments: 2, DamagedBlocks: 3, MissingSegments: 1,
			Oldest: time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC), Newest: time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC),
		},
		Unreadable: 7, Behind: 12, Lag: 90*time.Second + 400*time.Millisecond,
		Searches: headerfollow.Questions{Answered: observed(30*time.Millisecond, 30*time.Millisecond), Failed: 1, Aborted: 4},
	}
}

// rebuildFixture has a new file beside the one in use.
func rebuildFixture() headerfollow.Stats {
	stats := searchFixture()
	stats.State, stats.Reason = headerfollow.Following, ""
	stats.Rebuild = &headerfollow.Rebuild{Began: time.Date(2026, 12, 29, 12, 30, 0, 0, time.UTC), Rows: 2000, Bytes: 262144, Behind: 3012}
	return stats
}

// searchReply is the status after its way through the control socket.
func searchReply(t *testing.T, stats headerfollow.Stats, err error) (SearchStatus, string) {
	t.Helper()
	data, encodeErr := json.MarshalIndent(SearchStatusOf(stats, err), "", "  ")
	if encodeErr != nil {
		t.Fatal(encodeErr)
	}
	var decoded SearchStatus
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	return decoded, string(data) + "\n"
}

func TestSearchStatusMatchesTheGoldenCopies(t *testing.T) {
	status, data := searchReply(t, searchFixture(), nil)
	golden(t, "search.txt", status.Text())
	golden(t, "search.json", data)
	status, data = searchReply(t, headerfollow.Stats{}, nil)
	golden(t, "search-off.txt", status.Text())
	golden(t, "search-off.json", data)
	status, data = searchReply(t, rebuildFixture(), nil)
	golden(t, "search-rebuild.txt", status.Text())
	golden(t, "search-rebuild.json", data)
}

// Without an answer of the article store the lag is unknown, not zero, and the rest
// is there.
func TestSearchStatusWithoutTheArticleStore(t *testing.T) {
	status, data := searchReply(t, searchFixture(), errors.New("read\nfailed"))
	for _, want := range []string{"behind articles: unknown (read failed)\n", "lag: unknown (read failed)\n", "rows: 5000\n"} {
		if !strings.Contains(status.Text(), want) {
			t.Errorf("the status lacks %q:\n%s", want, status.Text())
		}
	}
	for _, want := range []string{`"behind_articles": null`, `"behind_articles_error": "read\nfailed"`, `"lag_seconds": null`, `"lag_seconds_error": "read\nfailed"`} {
		if !strings.Contains(data, want) {
			t.Errorf("the JSON lacks %s:\n%s", want, data)
		}
	}
}

func TestSearchSeries(t *testing.T) {
	for name, c := range map[string]struct {
		stats headerfollow.Stats
		err   error
		want  []string
		gone  []string
	}{
		"paused": {searchFixture(), nil, []string{
			"# TYPE gonn_search_state gauge",
			`gonn_search_state{state="off"} 0`,
			`gonn_search_state{state="rebuilding"} 0`,
			`gonn_search_state{state="following"} 0`,
			`gonn_search_state{state="paused"} 1`,
			`gonn_search_state{state="failed"} 0`,
			"gonn_search_complete 1",
			"gonn_search_rows 5000",
			"gonn_search_size_bytes 524288",
			"gonn_search_segments 2",
			"gonn_search_oldest_arrival_seconds 1796104800",
			"gonn_search_newest_arrival_seconds 1798545600",
			"gonn_search_behind_articles 12",
			"gonn_search_lag_seconds 90.4",
			"gonn_search_damaged_blocks 3",
			"gonn_search_missing_segments 1",
			"gonn_search_unreadable_articles 7",
			"gonn_search_rebuild_running 0",
			"# TYPE gonn_searches_total counter",
			`gonn_searches_total{kind="search",result="ok"} 2`,
			`gonn_searches_total{kind="search",result="failed"} 1`,
			`gonn_searches_total{kind="search",result="aborted"} 4`,
			`gonn_searches_total{kind="thread",result="ok"} 0`,
			"# TYPE gonn_search_duration_seconds histogram",
			`gonn_search_duration_seconds_bucket{kind="search",le="0.02"} 0`,
			`gonn_search_duration_seconds_bucket{kind="search",le="0.05"} 2`,
			`gonn_search_duration_seconds_sum{kind="search"} 0.06`,
			`gonn_search_duration_seconds_count{kind="thread"} 0`,
		}, []string{"gonn_search_rebuild_rows", "gonn_search_rebuild_size_bytes", "gonn_search_rebuild_behind_articles"}},
		"rebuild": {rebuildFixture(), nil, []string{
			`gonn_search_state{state="following"} 1`,
			"gonn_search_complete 1",
			"gonn_search_rows 5000",
			"gonn_search_behind_articles 12",
			"gonn_search_lag_seconds 90.4",
			"gonn_search_rebuild_running 1",
			"gonn_search_rebuild_rows 2000",
			"gonn_search_rebuild_size_bytes 262144",
			"gonn_search_rebuild_behind_articles 3012",
		}, nil},
		"off": {headerfollow.Stats{}, nil,
			[]string{`gonn_search_state{state="off"} 1`, "gonn_search_complete 0", "gonn_search_rows 0"},
			[]string{"gonn_search_behind_articles", "gonn_search_lag_seconds", "gonn_search_oldest_arrival_seconds", "gonn_search_newest_arrival_seconds"}},
		"store failed": {searchFixture(), errors.New("failed"),
			[]string{"gonn_search_rows 5000"}, []string{"gonn_search_behind_articles", "gonn_search_lag_seconds"}},
	} {
		text := "\n" + searchSeries(c.stats, c.err)
		for _, want := range c.want {
			if !strings.Contains(text, "\n"+want+"\n") && !strings.Contains(text, "\n"+want+" ") {
				t.Errorf("%s: the metrics lack %q:\n%s", name, want, text)
			}
		}
		for _, gone := range c.gone {
			if strings.Contains(text, "\n"+gone+" ") {
				t.Errorf("%s: the metrics have a sample of %s", name, gone)
			}
		}
	}
}
