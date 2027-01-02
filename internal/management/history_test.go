package management

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/attention"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/metrichistory"
)

// scraped is a line of a scrape.
type scraped struct {
	name   string
	labels map[string]string
	value  float64
}

func seriesName(text string) (name string, labels map[string]string) {
	name, rest, _ := strings.Cut(text, "{")
	labels = map[string]string{}
	for _, label := range seriesLabel.FindAllStringSubmatch(rest, -1) {
		labels[label[1]] = label[2]
	}
	return name, labels
}

// Each series of the history has the name and labels of series in a scrape, their
// type and the sum of their values. It says of which peer it is exactly if the
// scrape does.
func TestTheHistoryHasTheSeriesOfAScrape(t *testing.T) {
	c, search := goldenCountersFixture(), rebuildFixture()
	types := map[string]string{}
	var lines []scraped
	for line := range strings.Lines(prometheusText(c) + searchSeries(search, nil)) {
		line = strings.TrimSuffix(line, "\n")
		if header := seriesType.FindStringSubmatch(line); header != nil {
			types[header[1]] = header[2]
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		cut := strings.LastIndexByte(line, ' ')
		value, err := strconv.ParseFloat(line[cut+1:], 64)
		if err != nil {
			t.Fatal(err)
		}
		name, labels := seriesName(line[:cut])
		lines = append(lines, scraped{name, labels, value})
	}

	seen := map[string]bool{}
	peers := 0
	for _, reading := range historyReadings(c, &search, true) {
		if seen[reading.Name] {
			t.Errorf("%s is there twice", reading.Name)
		}
		seen[reading.Name] = true
		name, labels := seriesName(reading.Name)
		if labels["peer"] != reading.Peer {
			t.Errorf("%s is of the peer %q", reading.Name, reading.Peer)
		}
		if reading.Peer != "" {
			peers++
		}

		metric, value, kind := name, reading.Value, map[metrichistory.Kind]string{
			metrichistory.Rate: "counter", metrichistory.Gauge: "gauge", metrichistory.P99: "histogram"}[reading.Kind]
		if kind == "histogram" {
			metric, value = name+"_count", float64(reading.Times.Count)
		} else if of, cut := strings.CutSuffix(name, "_count"); cut {
			name, kind = of, "histogram"
		} else if of, cut := strings.CutSuffix(name, "_sum"); cut {
			name, kind = of, "histogram"
		}
		if types[name] != kind {
			t.Errorf("%s is a %q in a scrape, not a %s", reading.Name, types[name], kind)
		}
		sum, found := 0.0, false
	lines:
		for _, line := range lines {
			if line.name != metric {
				continue
			}
			for label, value := range labels {
				if line.labels[label] != value {
					continue lines
				}
			}
			found = true
			sum += line.value
		}
		if !found || math.Abs(sum-value) > 1e-6*math.Abs(value) {
			t.Errorf("%s has %g, and %g in a scrape", reading.Name, value, sum)
		}
	}
	// The queue of the second peer cannot be read. The third one only sends.
	if peers != 12+11+1 {
		t.Errorf("%d series are of a peer, want 24", peers)
	}
	for _, name := range []string{
		`gonn_spam_hits_total{check="body",action="drop"}`, "gonn_spam_errors_total",
		`gonn_articles_total{decision="spam"}`,
		`gonn_spam_rule_hits_total{rule="casino"}`, `gonn_spam_peer_hits_total{peer="sender.example"}`,
	} {
		if !seen[name] {
			t.Errorf("%s is missing", name)
		}
	}
}

// Of very many rules, the history has only some.
func TestTheHistoryHasNotEveryRule(t *testing.T) {
	t.Parallel()
	c := goldenCountersFixture()
	c.SpamCounts.Rules = append(slices.Clone(c.SpamCounts.Rules), counters.SpamRuleHits{Name: "rare", Hits: 1})
	for _, reading := range historyReadings(c, nil, false) {
		if strings.Contains(reading.Name, "rare") {
			t.Errorf("%s is there", reading.Name)
		}
	}
}

var errUnread = errors.New("disk gone")

// What gonn cannot read is a gap in the history, and not 0.
func TestTheHistoryLeavesOutWhatIsNotKnown(t *testing.T) {
	c, search := goldenCountersFixture(), rebuildFixture()
	c.StorageFreeErr, c.ArticleStore.SizeErr, c.ArticleStore.CompactionDebtErr = errUnread, errUnread, errUnread
	for _, reading := range historyReadings(c, &search, false) {
		switch reading.Name {
		case "gonn_storage_free_bytes", "gonn_article_store_size_bytes", "gonn_article_store_compaction_debt_bytes",
			"gonn_search_behind_articles", "gonn_search_lag_seconds":
			t.Errorf("%s has %g", reading.Name, reading.Value)
		}
	}
	for _, reading := range historyReadings(c, nil, false) {
		if strings.HasPrefix(reading.Name, "gonn_search") {
			t.Errorf("%s is there without searches", reading.Name)
		}
	}
}

// The rules for what needs attention ask the history for series that it keeps, of the
// kind that they expect. A wrong name would only be a rule that never holds.
func TestTheHistoryHasWhatAttentionAsksFor(t *testing.T) {
	c, search := goldenCountersFixture(), rebuildFixture()
	c.Peers[1].WaitingErr = nil
	kept := map[string]metrichistory.Kind{}
	for _, reading := range historyReadings(c, &search, true) {
		kept[reading.Name] = reading.Kind
	}
	if len(c.Spools) == 0 {
		t.Fatal("the fixture has no buffer")
	}
	for _, name := range attention.Query(attention.State{Now: time.Now(), Counters: c, Search: search}).Series {
		want := metrichistory.Gauge
		if metric, _ := seriesName(name); strings.HasSuffix(metric, "_total") || strings.HasSuffix(metric, "_count") || strings.HasSuffix(metric, "_sum") {
			want = metrichistory.Rate
		}
		if kept[name] != want {
			t.Errorf("%s is a %q in the history; want %s", name, kept[name], want)
		}
	}
}

// Past the limit of series, a peer keeps only what is needed. Without that, no warning
// would tell of it.
func TestWhatWarningsLookAtIsNeeded(t *testing.T) {
	t.Parallel()
	c := goldenCountersFixture()
	c.Peers = slices.Clone(c.Peers)
	for i := range c.Peers {
		c.Peers[i].WaitingErr = nil
	}
	needed := map[string]bool{}
	for _, reading := range historyReadings(c, nil, false) {
		if reading.Needed {
			needed[reading.Name] = true
		}
	}
	for _, name := range attention.Query(attention.State{Counters: c}).Series {
		if strings.Contains(name, "{peer=") && !needed[name] {
			t.Errorf("%s is not needed", name)
		}
		delete(needed, name)
	}
	for name := range needed {
		t.Errorf("no warning looks at %s", name)
	}
}
