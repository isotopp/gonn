package headerfile

import (
	"bufio"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"mime"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// BenchmarkSearch searches files of made-up articles, whose headers have the
// shape of those that `make menu-load` feeds. By default it has one small file:
//
//	go test -mod=vendor -run '^$' -bench Search -benchtime 20x ./internal/headerfile
//
// GONN_BENCH_ROWS is a list of file sizes in rows, and GONN_BENCH_READERS one
// of numbers of goroutines. With GONN_BENCH_COLD=1 the file is dropped from
// the system's file cache before each search. Files of 5 million rows take
// about 0.7 GB; GONN_BENCH_DIR names a directory in which they are kept for
// the next run:
//
//	GONN_BENCH_ROWS=1000000,5000000 GONN_BENCH_READERS=1,4,8 GONN_BENCH_DIR=/var/tmp/bench \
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
			limit int
			find  func(b *block, limit int, found []int) []int
			// found is the least number of hits, or -1 for none.
			found int
		}{
			{"rare", 50, searchFor(Query{Subject: []string{thread}}), 1},
			{"none", 50, searchFor(Query{Subject: []string{"zebrafink"}}), -1},
			{"none, much alike", 50, searchFor(Query{Subject: []string{"fahrplan im nachsten jahrhundert"}}), -1},
			{"none, author and subject", 50, searchFor(Query{Subject: []string{"garten"}, Author: []string{"zebra"}}), -1},
			{"frequent", 50, searchFor(Query{Subject: []string{"garten"}}), 50},
			{"author and subject", 50, searchFor(Query{Subject: []string{"tomaten"}, Author: []string{"juergen395"}}), 50},
			{"all in one group", math.MaxInt, searchFor(Query{Subject: []string{"garten"}, Group: benchSmallGroup}), 1},
			{"none in one group", 50, searchFor(Query{Subject: []string{"zebrafink"}, Group: benchSmallGroup}), -1},
			{"replies", math.MaxInt, repliesTo(corpus.id(root)), 1},
		} {
			for _, readers := range benchNumbers(b, "GONN_BENCH_READERS", "4") {
				b.Run(fmt.Sprintf("rows=%d/%s/readers=%d", rows, c.name, readers), func(b *testing.B) {
					var times []time.Duration
					b.ReportAllocs()
					for b.Loop() {
						if os.Getenv("GONN_BENCH_COLD") != "" {
							b.StopTimer()
							if err := dropFileCache(file.Name()); err != nil {
								b.Fatal(err)
							}
							b.StartTimer()
						}
						began := time.Now()
						hits, err := scan(file, readers, c.limit, c.find)
						times = append(times, time.Since(began))
						if err != nil || c.found < 0 && len(hits) > 0 || len(hits) < c.found {
							b.Fatalf("%d hits, %v", len(hits), err)
						}
					}
					slices.Sort(times)
					b.ReportMetric(0, "ns/op")
					b.ReportMetric(times[len(times)/2].Seconds()*1000, "ms-median")
					b.ReportMetric(times[len(times)-1].Seconds()*1000, "ms-slowest")
					b.ReportMetric(benchLoad(b), "load")
				})
			}
		}
	}
}

// BenchmarkThread finds all articles below the first one of a thread, also the
// answers to answers, in one pass from the oldest row on: an article nearly
// always arrives after the one it answers. The settings are those of
// BenchmarkSearch; it always uses one goroutine.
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
			raw := make([]byte, BlockSize)
			b.ReportAllocs()
			for b.Loop() {
				thread := map[uint64]bool{hashOf(corpus.id(root)): true}
				for at := int64(0); ; at += BlockSize {
					if _, err := file.ReadAt(raw, at); err == io.EOF {
						break
					} else if err != nil {
						b.Fatal(err)
					}
					block, err := openBlock(raw)
					if err != nil {
						b.Fatal(err)
					}
					for i := range block.rows {
						if parent := block.parent(i); parent != 0 && thread[parent] {
							thread[block.message(i)] = true
						}
					}
				}
				if len(thread) != want {
					b.Fatalf("a thread of %d articles; want %d", len(thread), want)
				}
			}
			b.ReportMetric(float64(want), "articles")
			b.ReportMetric(benchLoad(b), "load")
		})
	}
}

func searchFor(q Query) func(*block, int, []int) []int {
	return func(b *block, limit int, found []int) []int { return b.search(&q, limit, found) }
}

func repliesTo(messageID string) func(*block, int, []int) []int {
	parent := hashOf(messageID)
	return func(b *block, _ int, found []int) []int {
		for i := range b.rows {
			if b.parent(i) == parent {
				found = append(found, i)
			}
		}
		return found
	}
}

// scan runs find on the blocks of a file, the newest first, with a number of
// goroutines, until the newest blocks together have limit hits. It returns the
// history IDs.
func scan(file *os.File, readers, limit int, find func(*block, int, []int) []int) ([]int64, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	blocks := int(info.Size() / BlockSize)
	var next atomic.Int64
	var enough atomic.Bool
	var mu sync.Mutex
	hits, done, whole, found := map[int][]int64{}, make([]bool, blocks), 0, 0
	var failed error
	var wait sync.WaitGroup
	for range readers {
		wait.Go(func() {
			raw := make([]byte, BlockSize)
			var rows []int
			for !enough.Load() {
				n := int(next.Add(1)) - 1 // counted from the end
				if n >= blocks {
					return
				}
				_, err := file.ReadAt(raw, int64(blocks-1-n)*BlockSize)
				b, damage := openBlock(raw)
				rows = rows[:0]
				if err = errors.Join(err, damage); err == nil {
					rows = find(&b, limit, rows)
				}
				mu.Lock()
				for _, i := range rows {
					hits[n] = append(hits[n], b.id(i))
				}
				for done[n] = true; whole < blocks && done[whole]; whole++ {
					found += len(hits[whole])
				}
				failed = errors.Join(failed, err)
				if found >= limit || err != nil {
					enough.Store(true)
				}
				mu.Unlock()
			}
		})
	}
	wait.Wait()
	var ids []int64
	for n := range whole {
		ids = append(ids, hits[n]...)
	}
	return ids[:min(len(ids), limit)], failed
}

// benchFile writes the rows of a corpus to a file, or finds it in
// GONN_BENCH_DIR.
func benchFile(b *testing.B, corpus *benchCorpus) *os.File {
	b.Helper()
	dir := os.Getenv("GONN_BENCH_DIR")
	if dir == "" {
		dir = b.TempDir()
	}
	rows := len(corpus.roots)
	path := filepath.Join(dir, fmt.Sprintf("%d.headers", rows))
	if _, err := os.Stat(path); err != nil {
		began := time.Now()
		out, err := os.Create(path + ".new")
		if err != nil {
			b.Fatal(err)
		}
		buffered := bufio.NewWriterSize(out, 4<<20)
		w := newBlockWriter(BlockSize)
		for i := range rows {
			row := corpus.row(i)
			if !w.add(row) {
				_, _ = buffered.Write(w.finish())
				w.add(row)
			}
		}
		_, _ = buffered.Write(w.finish())
		if err := errors.Join(buffered.Flush(), out.Close(), os.Rename(path+".new", path)); err != nil {
			b.Fatal(err)
		}
		b.Logf("wrote %d rows in %v", rows, time.Since(began).Round(time.Millisecond))
	}
	file, err := os.Open(path)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = file.Close() })
	size, err := io.Copy(io.Discard, file) // into the file cache
	if err != nil {
		b.Fatal(err)
	}
	b.Logf("%d rows of %.1f bytes, %.0f MB", rows, float64(size)/float64(rows), float64(size)/1e6)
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
