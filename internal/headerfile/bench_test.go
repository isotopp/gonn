package headerfile

import (
	"encoding/base64"
	"fmt"
	"math"
	"math/rand/v2"
	"mime"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// BenchmarkSearch searches files of made-up articles, whose headers have the
// shape of those that `make menu-load` feeds. By default it has one small file:
//
//	go test -mod=vendor -run '^$' -bench Search -benchtime 20x ./internal/headerfile
//
// GONN_BENCH_ROWS is a list of file sizes in rows. With GONN_BENCH_COLD=1 the
// file is dropped from the system's file cache before each search. Files of 5
// million rows take about 0.7 GB; GONN_BENCH_DIR names a directory in which they
// are kept for the next run:
//
//	GONN_BENCH_ROWS=1000000,5000000 GONN_BENCH_DIR=/var/tmp/bench \
//	go test -mod=vendor -run '^$' -bench Search -benchtime 20x ./internal/headerfile
//
// B/op is all that a search allocates, its buffers included. load is the
// machine's load average after the case.
func BenchmarkSearch(b *testing.B) {
	for _, rows := range benchNumbers(b, "GONN_BENCH_ROWS", "200000") {
		corpus := newBenchCorpus(rows)
		file := benchFile(b, corpus)
		// A thread from the first third of the file.
		root := corpus.root(rows / 3)
		thread := fmt.Sprintf("(%d)", root)
		for _, c := range []struct {
			name  string
			query Query
			// found is the least number of hits, or -1 for none.
			found int
		}{
			{"rare", Query{Subject: []string{thread}, Limit: 50}, 1},
			{"none", Query{Subject: []string{"zebrafink"}, Limit: 50}, -1},
			{"none, much alike", Query{Subject: []string{"fahrplan im nachsten jahrhundert"}, Limit: 50}, -1},
			{"none, author and subject", Query{Subject: []string{"garten"}, Author: []string{"zebra"}, Limit: 50}, -1},
			{"frequent", Query{Subject: []string{"garten"}, Limit: 50}, 50},
			{"frequent, from the middle", Query{Subject: []string{"garten"}, Limit: 50, Before: int64(rows / 2)}, 50},
			{"author and subject", Query{Subject: []string{"tomaten"}, Author: []string{"juergen395"}, Limit: 50}, 50},
			{"all in one group", Query{Subject: []string{"garten"}, Group: benchSmallGroup, Limit: math.MaxInt}, 1},
			{"none in one group", Query{Subject: []string{"zebrafink"}, Group: benchSmallGroup, Limit: 50}, -1},
			{"none, all groups shown", Query{Subject: []string{"zebrafink"}, Group: benchHides(benchGroups + 1), Limit: 50}, -1},
			{"none, one row in ten hidden", Query{Subject: []string{"zebrafink"}, Group: benchHides(175), Limit: 50}, -1},
			{"none, half of the rows hidden", Query{Subject: []string{"zebrafink"}, Group: benchHides(20), Limit: 50}, -1},
			{"none, frequent in hidden rows", Query{Subject: []string{"garten"}, Author: []string{"zebra"}, Group: benchHides(20), Limit: 50}, -1},
			{"none in no group", Query{Subject: []string{"garten"}, Group: func([]byte) bool { return false }, Limit: 50}, -1},
			{"replies", Query{Parent: corpus.id(root), Limit: math.MaxInt}, 1},
			{"the article", Query{MessageID: corpus.id(root), Limit: 2}, 1},
		} {
			b.Run(fmt.Sprintf("rows=%d/%s", rows, c.name), func(b *testing.B) {
				var times []time.Duration
				b.ReportAllocs()
				for b.Loop() {
					b.StopTimer()
					benchCold(b, file)
					b.StartTimer()
					began := time.Now()
					hits, err := file.Search(b.Context(), c.query)
					times = append(times, time.Since(began))
					if err != nil || c.found < 0 && len(hits) > 0 || len(hits) < c.found {
						b.Fatalf("%d hits, %v", len(hits), err)
					}
				}
				benchTimes(b, times)
			})
		}
	}
}

// BenchmarkHiddenWord searches for a word that is in the subject of each tenth
// article, which are all in a group that the search does not cover, and for one
// of the same length that is nowhere. The two must take the same time, or else
// it tells what hidden articles are about.
func BenchmarkHiddenWord(b *testing.B) {
	const rows = 400_000
	file, err := Open(b.TempDir(), Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer file.Close()
	for i := range rows {
		row := Row{
			ID: int64(i) + 1, Arrived: time.Unix(1_790_000_000, 0), Posted: time.Unix(1_790_000_000, 0), MessageID: fmt.Sprint(i),
			Subject: "Re: What did you read this week?", Name: "Anna", Address: "anna@example.net", Groups: []Group{{"shown", int64(i)}},
		}
		if i%10 == 0 {
			row.Subject, row.Groups[0].Name = "Re: Where does the merger stand?", "hidden"
		}
		if err := file.Append(row); err != nil {
			b.Fatal(err)
		}
	}
	for _, c := range []struct{ name, word string }{{"in hidden articles", "merger"}, {"nowhere", "mergel"}} {
		b.Run(c.name, func(b *testing.B) {
			var times []time.Duration
			for b.Loop() {
				began := time.Now()
				hits, err := file.Search(b.Context(), Query{
					Subject: []string{c.word}, Group: func(name []byte) bool { return string(name) == "shown" }, Limit: 50,
				})
				times = append(times, time.Since(began))
				if err != nil || len(hits) > 0 {
					b.Fatalf("%d hits, %v", len(hits), err)
				}
			}
			benchTimes(b, times)
		})
	}
}

// benchCold drops the segments from the system's file cache if GONN_BENCH_COLD
// is set.
func benchCold(b *testing.B, file *File) {
	b.Helper()
	if os.Getenv("GONN_BENCH_COLD") == "" {
		return
	}
	for _, s := range file.segments {
		if err := dropFileCache(s.file.Name()); err != nil {
			b.Fatal(err)
		}
	}
}

func benchTimes(b *testing.B, times []time.Duration) {
	b.Helper()
	slices.Sort(times)
	b.ReportMetric(0, "ns/op")
	b.ReportMetric(times[len(times)/2].Seconds()*1000, "ms-median")
	b.ReportMetric(times[len(times)-1].Seconds()*1000, "ms-slowest")
	b.ReportMetric(benchLoad(b), "load")
}

// BenchmarkThread finds all articles below the first one of a thread, also the
// answers to answers. The settings are those of BenchmarkSearch.
func BenchmarkThread(b *testing.B) {
	for _, rows := range benchNumbers(b, "GONN_BENCH_ROWS", "200000") {
		corpus := newBenchCorpus(rows)
		file := benchFile(b, corpus)
		root := corpus.root(rows / 3)
		want := 0
		for _, other := range corpus.roots {
			if int(other) == root {
				want++
			}
		}
		b.Run(fmt.Sprintf("rows=%d", rows), func(b *testing.B) {
			var times []time.Duration
			b.ReportAllocs()
			for b.Loop() {
				b.StopTimer()
				benchCold(b, file)
				b.StartTimer()
				began := time.Now()
				hits, err := file.Thread(b.Context(), []string{corpus.id(root)}, math.MaxInt)
				times = append(times, time.Since(began))
				if err != nil || len(hits) != want {
					b.Fatalf("a thread of %d articles, %v; want %d", len(hits), err, want)
				}
			}
			b.ReportMetric(float64(want), "articles")
			benchTimes(b, times)
		})
	}
}

// benchFile opens the header file with the rows of a corpus, and appends what
// is missing. It is in GONN_BENCH_DIR, if that is set.
func benchFile(b *testing.B, corpus *benchCorpus) *File {
	b.Helper()
	dir := os.Getenv("GONN_BENCH_DIR")
	if dir == "" {
		dir = b.TempDir()
	}
	rows := len(corpus.roots)
	began := time.Now()
	file, err := Open(filepath.Join(dir, fmt.Sprintf("%d.headers", rows)), Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = file.Close() })
	opened, first := time.Since(began), file.Stats().Last
	for i := int(first); i < rows; i++ { // Row i has the ID i+1.
		if err := file.Append(corpus.row(i)); err != nil {
			b.Fatal(err)
		}
	}
	if err := file.Sync(); err != nil {
		b.Fatal(err)
	}
	// A pass over all of it brings it into the file cache.
	if _, err := file.Thread(b.Context(), nil, 1); err != nil {
		b.Fatal(err)
	}
	stats := file.Stats()
	b.Logf("opened with %d rows in %v, %d appended in %v; %.1f bytes a row, %.0f MB", first, opened, int64(rows)-first,
		(time.Since(began) - opened).Round(time.Millisecond), float64(stats.Bytes)/float64(rows), float64(stats.Bytes)/1e6)
	return file
}

// benchCorpus is a number of articles in the order of their arrival, the same
// in every run. Six in seven answer an earlier article of their group, about
// 300 back on average, and one in twenty is in two groups. A few of the 300
// groups get most of them.
type benchCorpus struct {
	// parents has the index of the article that each answers, or -1, and roots
	// that of the first in its thread. groups has the numbers of its groups,
	// the second 0 if there is none, and numbers the article's number in each.
	parents, roots  []int32
	groups, numbers [][2]int32
}

const benchGroups = 300

func newBenchCorpus(articles int) *benchCorpus {
	random := rand.New(rand.NewPCG(3, 3))
	c := &benchCorpus{}
	inGroup := make([][]int32, benchGroups+1)
	for i := range int32(articles) {
		groups := [2]int32{int32(math.Pow(benchGroups, random.Float64()))}
		if other := int32(1 + random.IntN(benchGroups)); random.IntN(20) == 0 && other != groups[0] {
			groups[1] = other
		}
		parent, root := int32(-1), i
		before := inGroup[groups[0]]
		if back := 1 + int(random.ExpFloat64()*300); back <= len(before) && random.IntN(7) != 0 {
			parent = before[len(before)-back]
			root = c.roots[parent]
		}
		var numbers [2]int32
		for g, group := range groups {
			if group > 0 {
				inGroup[group] = append(inGroup[group], i)
				numbers[g] = int32(len(inGroup[group]))
			}
		}
		c.parents, c.roots = append(c.parents, parent), append(c.roots, root)
		c.groups, c.numbers = append(c.groups, groups), append(c.numbers, numbers)
	}
	return c
}

func benchGroup(group int32) string {
	return fmt.Sprintf("alt.%s.group-%d", []string{"comp", "talk", "fan", "culture"}[group%4], group)
}

// benchSmallGroup is a group that has one article in some 1,000.
var benchSmallGroupName = benchGroup(benchGroups - 1)

func benchSmallGroup(name []byte) bool { return string(name) == benchSmallGroupName }

// benchHides hides the groups from this number on. Of the rows, a share of
// 1 - log(first)/log(benchGroups) is in one of them.
func benchHides(first int) func(name []byte) bool {
	return func(name []byte) bool {
		_, digits, _ := strings.Cut(string(name), "-")
		number, _ := strconv.Atoi(digits)
		return number < first
	}
}

func (c *benchCorpus) root(i int) int { return int(c.roots[i]) }

func (c *benchCorpus) id(i int) string {
	random := rand.New(rand.NewPCG(uint64(i), 1))
	return fmt.Sprintf("<%016x.%08x@news%d.example.net>", random.Uint64(), random.Uint32(), random.IntN(97))
}

var benchSubjects = []string{"Grüße aus dem Garten, Frage zu Tomaten", "Re-reading the old manuals", "Which terminal do you use now?",
	"Änderungen am Fahrplan im nächsten Jahr", "Boot loader does not find the second disk", "Café in der Nähe gesucht",
	"Looking for a replacement power supply, 12 V", "What did you read this week?"}

// row returns the row of article i, with what its header says.
func (c *benchCorpus) row(i int) Row {
	random := rand.New(rand.NewPCG(4, uint64(i)))
	arrived := time.Unix(1_790_000_000+int64(i), 0)
	row := Row{
		ID: int64(i) + 1, Arrived: arrived, Posted: arrived.Add(-time.Duration(random.IntN(600)) * time.Second), MessageID: c.id(i),
	}
	for g, group := range c.groups[i] {
		if group > 0 {
			row.Groups = append(row.Groups, Group{benchGroup(group), int64(c.numbers[i][g])})
		}
	}
	root := c.root(i)
	row.Subject = fmt.Sprintf("%s (%d)", benchSubjects[root%len(benchSubjects)], root)
	if c.parents[i] >= 0 {
		row.Subject, row.Parent = "Re: "+row.Subject, c.id(int(c.parents[i]))
	}
	author := random.IntN(400)
	row.Name, row.Address = fmt.Sprintf("Reader %d", author), fmt.Sprintf("reader%d@example.net", author)
	if author%5 == 0 {
		row.Name, row.Address = fmt.Sprintf("Jürgen Müller %d", author), fmt.Sprintf("juergen%d@example.net", author)
	}
	return row
}

// text returns article i as `make menu-load` makes them (tests/menu_load_test.go).
func (c *benchCorpus) text(i int) string {
	row, random := c.row(i), rand.New(rand.NewPCG(5, uint64(i)))
	var references []string
	for p := c.parents[i]; p >= 0; p = c.parents[p] {
		references = append(references, c.id(int(p)))
	}
	slices.Reverse(references)
	if len(references) > 21 {
		references = slices.Delete(references, 1, len(references)-20)
	}
	subject, answers := strings.CutPrefix(row.Subject, "Re: ")
	subject = strings.ReplaceAll(mime.QEncoding.Encode("utf-8", subject), "?= =?", "?=\r\n =?")
	if answers {
		subject = "Re: " + subject
	}
	var groups []string
	for _, group := range row.Groups {
		groups = append(groups, group.Name)
	}
	date := row.Posted.UTC().Format(time.RFC1123Z)
	trace := base64.StdEncoding.EncodeToString(fmt.Appendf(nil, "%064d", random.Uint64()))
	var text strings.Builder
	text.WriteString("Path: feeder.example.net!news.example.org!peer2.example.com!usenet.example.edu!reader.example.net!.POSTED.203.0.113.7!not-for-mail\r\n" +
		"From: " + mime.BEncoding.Encode("utf-8", row.Name) + " <" + row.Address + ">\r\nNewsgroups: " + strings.Join(groups, ",") +
		"\r\nSubject: " + subject + "\r\nDate: " + date + "\r\nOrganization: A site that carries text groups\r\nMessage-ID: " + row.MessageID + "\r\n")
	if len(references) > 0 {
		text.WriteString("References: " + strings.Join(references, "\r\n ") + "\r\n")
	}
	text.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8; format=flowed\r\nContent-Transfer-Encoding: 8bit\r\n" +
		"Injection-Date: " + date + "\r\nInjection-Info: reader.example.net; posting-host=\"203.0.113.7\";\r\n" +
		"\tlogging-data=\"" + trace + "\"; mail-complaints-to=\"abuse@example.net\"\r\n" +
		"User-Agent: Example Newsreader/115.0\r\nCancel-Lock: sha256:" + trace[:44] + "\r\nContent-Language: en-GB\r\n\r\n")
	length := min(int(1200*math.Exp(0.9*random.NormFloat64())), 60000)
	for end := text.Len() + length; text.Len() < end; {
		text.WriteString("> Some lines quote what somebody else wrote before, and are as long.\r\n" +
			"This is an answer, with an umlaut in it: für. Most lines are this long.\r\n\r\n")
	}
	return text.String()
}

func benchNumbers(b *testing.B, name, usual string) []int {
	b.Helper()
	value := os.Getenv(name)
	if value == "" {
		value = usual
	}
	var numbers []int
	for part := range strings.SplitSeq(value, ",") {
		number, err := strconv.Atoi(part)
		if err != nil || number < 1 {
			b.Fatalf("%s: %q is not a list of numbers", name, value)
		}
		numbers = append(numbers, number)
	}
	return numbers
}

// benchLoad is the load of the machine over the last minute.
func benchLoad(b *testing.B) float64 {
	output, err := exec.Command("uptime").Output()
	if err != nil {
		b.Fatal(err)
	}
	_, loads, _ := strings.Cut(string(output), "load average")
	_, loads, _ = strings.Cut(loads, ": ")
	first, _, _ := strings.Cut(strings.TrimSpace(loads), " ")
	load, err := strconv.ParseFloat(strings.TrimSuffix(first, ","), 64)
	if err != nil {
		b.Fatal(err)
	}
	return load
}
