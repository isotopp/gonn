package management

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/doctable"
)

// The reference doc that the tests here check against what the code prints.
const metricsDoc = "../../docs/reference/metrics.md"

// What the tests read of metrics.md, in tables only (see doctable):
//
//   - the table with the columns "Series", "Type", "Labels" and "Meaning". The
//     code spans of Series are the names, those of Labels the names of the labels,
//     without the "le" of a histogram.
//   - the table with the columns "Line" and "Series". The code spans of Line are
//     the names of lines of gonn stats, with <placeholders>. A span after the
//     first may leave out the words it begins with: `a b c`, `d` are "a b c" and
//     "a b d". A semicolon in the cell begins anew. A row without a series is not
//     read.

// metricsTable returns the table with the columns named, and their places.
func metricsTable(t *testing.T, names ...string) (doctable.Table, []int) {
	t.Helper()
	tables, err := doctable.Read(metricsDoc)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		if slices.Equal(table.Header, names) {
			columns := make([]int, len(names))
			for i, name := range names {
				columns[i] = table.Column(name)
			}
			return table, columns
		}
	}
	t.Fatalf("%s has no table with the columns %q", metricsDoc, names)
	return doctable.Table{}, nil
}

type series struct {
	kind   string
	labels map[string]map[string]bool // The values by the name of the label.
}

var (
	seriesType  = regexp.MustCompile(`^# TYPE (\S+) (\S+)$`)
	seriesValue = regexp.MustCompile(`^([a-z_]+)(?:\{(.*)\})? \S+$`)
	seriesLabel = regexp.MustCompile(`([a-z_]+)="((?:[^"\\]|\\.)*)"`)
)

// allSeries returns every series that a scrape can have.
func allSeries(t *testing.T) map[string]*series {
	t.Helper()
	found := map[string]*series{}
	text := prometheusText(goldenCountersFixture()) + searchSeries(rebuildFixture(), nil)
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		if header := seriesType.FindStringSubmatch(line); header != nil {
			found[header[1]] = &series{kind: header[2]}
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		value := seriesValue.FindStringSubmatch(line)
		if value == nil {
			t.Fatalf("cannot read the line %q", line)
		}
		s := found[value[1]]
		for _, suffix := range []string{"_bucket", "_sum", "_count"} {
			if name, cut := strings.CutSuffix(value[1], suffix); s == nil && cut {
				s = found[name]
			}
		}
		if s == nil {
			t.Fatalf("%s has no type", value[1])
		}
		if s.labels == nil {
			s.labels = map[string]map[string]bool{}
		}
		for _, label := range seriesLabel.FindAllStringSubmatch(value[2], -1) {
			if label[1] == "le" {
				continue
			}
			if s.labels[label[1]] == nil {
				s.labels[label[1]] = map[string]bool{}
			}
			s.labels[label[1]][label[2]] = true
		}
	}
	for name, s := range found {
		if s.labels == nil {
			t.Errorf("the fixtures give %s no value, so its labels are not known", name)
		}
	}
	return found
}

// metrics.md has exactly the series of a scrape, with their types and labels.
func TestTheReferenceDocHasEverySeries(t *testing.T) {
	inCode := allSeries(t)
	table, columns := metricsTable(t, "Series", "Type", "Labels", "Meaning")
	onPage := map[string]bool{}
	for _, row := range table.Rows {
		where := metricsDoc + ":" + strconv.Itoa(row.Line)
		names := doctable.Code(row.Cells[columns[0]])
		if len(names) == 0 {
			t.Errorf("%s: no code span in the Series column", where)
		}
		if row.Cells[columns[3]] == "" {
			t.Errorf("%s: %q has no meaning", where, names)
		}
		for _, name := range names {
			if onPage[name] {
				t.Errorf("%s: %s has a second row", where, name)
			}
			onPage[name] = true
			s := inCode[name]
			if s == nil {
				t.Errorf("%s: gonn has no series %s", where, name)
				continue
			}
			if got := row.Cells[columns[1]]; got != s.kind {
				t.Errorf("%s: %s is a %s, not a %s", where, name, s.kind, got)
			}
			labels := doctable.Code(row.Cells[columns[2]])
			if want := slices.Sorted(maps.Keys(s.labels)); !slices.Equal(slices.Sorted(slices.Values(labels)), want) {
				t.Errorf("%s: %s has the labels %q, not %q", where, name, want, labels)
			}
		}
	}
	for name := range inCode {
		if !onPage[name] {
			t.Errorf("%s lacks the series %s", metricsDoc, name)
		}
	}
	if t.Failed() {
		t.Log("the comment above metricsTable in docs_test.go says what this test reads of the page")
	}
}

// metrics.md names each value that a label can have, but for names and calls.
// It does not have to say which label the value is for.
func TestTheReferenceDocHasEveryLabelValue(t *testing.T) {
	data, err := os.ReadFile(metricsDoc)
	if err != nil {
		t.Fatal(err)
	}
	for name, s := range allSeries(t) {
		for label, values := range s.labels {
			if slices.Contains([]string{"peer", "buffer", "metabuf", "store", "call", "rule"}, label) {
				continue
			}
			for value := range values {
				if text := string(data); !strings.Contains(text, "`"+value+"`") && !strings.Contains(text, label+`="`+value+`"`) {
					t.Errorf("%s does not have the value %q of the label %s (%s)", metricsDoc, value, label, name)
				}
			}
		}
	}
}

// metrics.md has exactly the lines of gonn stats that show counters, and says for
// each series of a scrape which line shows it. gonn stats leaves out the series
// about searches, and about the process, whose names do not begin with gonn_.
func TestTheReferenceDocHasEveryLineOfStats(t *testing.T) {
	lines := map[string]bool{} // Whether the page has it.
	for _, line := range strings.Split(textOf(goldenCountersFixture()), "\n") {
		if name, _, ok := strings.Cut(line, ": "); ok {
			lines[name] = false
		}
	}
	inCode := allSeries(t)
	shown := map[string]bool{}
	table, columns := metricsTable(t, "Line", "Series")
	for _, row := range table.Rows {
		where := metricsDoc + ":" + strconv.Itoa(row.Line)
		found := false
		for _, name := range doctable.Code(row.Cells[columns[1]]) {
			if strings.HasPrefix(name, "gonn_") {
				found, shown[name] = true, true
				if inCode[name] == nil {
					t.Errorf("%s: gonn has no series %s", where, name)
				}
			}
		}
		if !found {
			continue
		}
		for _, group := range strings.Split(row.Cells[columns[0]], ";") {
			for i, span := range doctable.Code(group) {
				names := []string{span}
				if i > 0 {
					first := strings.Fields(doctable.Code(group)[0])
					for n := 1; n < len(first); n++ {
						names = append(names, strings.Join(first[:n], " ")+" "+span)
					}
				}
				is := false
				for line := range lines {
					if slices.ContainsFunc(names, func(name string) bool { return statsLine(name).MatchString(line) }) {
						is, lines[line] = true, true
					}
				}
				if !is {
					t.Errorf("%s: gonn stats has no line %q", where, span)
				}
			}
		}
	}
	for line, has := range lines {
		if !has {
			t.Errorf("%s lacks the line %q of gonn stats", metricsDoc, line)
		}
	}
	for name := range inCode {
		if !shown[name] && strings.HasPrefix(name, "gonn_") && !strings.HasPrefix(name, "gonn_search") {
			t.Errorf("%s does not say which line of gonn stats shows %s", metricsDoc, name)
		}
	}
	if t.Failed() {
		t.Log("the comment above metricsTable in docs_test.go says what this test reads of the page")
	}
}

var placeholder = regexp.MustCompile(`<[^>]+>`)

// statsLine returns a pattern for a line with this name on the page.
func statsLine(name string) *regexp.Regexp {
	return regexp.MustCompile("^" + placeholder.ReplaceAllString(regexp.QuoteMeta(name), `\S+`) + "$")
}
