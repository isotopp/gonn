package metrichistory

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/latency"
)

const (
	taken   = `gonn_articles_total{decision="accepted"}`
	waiting = `gonn_outbound_waiting{peer="a.example"}`
	replies = `gonn_transit_reply_duration_seconds{command="check"}`
)

// noon is a full hour.
var noon = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

// bench is a history whose clock and readings the test sets. Nothing in it
// waits for time to pass.
type bench struct {
	*History
	t        *testing.T
	wall     time.Time
	elapsed  time.Duration
	readings []Reading
	log      *bytes.Buffer
}

func newBench(t *testing.T) *bench {
	t.Helper()
	b := &bench{t: t, wall: noon.Add(30 * time.Second), log: &bytes.Buffer{}}
	b.History = b.start(filepath.Join(t.TempDir(), Filename))
	return b
}

// start makes a history without its goroutine, as after a start of the daemon.
func (b *bench) start(path string) *History {
	h := newHistory(Options{
		Path: path, Sample: func(context.Context) []Reading { return slices.Clone(b.readings) },
		Now:     func() time.Time { return b.wall },
		Elapsed: func() time.Duration { return b.elapsed },
		Log:     slog.New(slog.NewTextHandler(b.log, nil)),
	})
	b.t.Cleanup(h.close)
	h.enabled = true
	return h
}

// pass lets time go by, on both clocks.
func (b *bench) pass(d time.Duration) {
	b.wall = b.wall.Add(d)
	b.elapsed += d
}

// minute samples readings a minute after the last sample.
func (b *bench) minute(readings ...Reading) {
	b.pass(time.Minute)
	b.readings = readings
	b.sample(b.t.Context())
}

func rate(total float64) Reading { return Reading{Name: taken, Kind: Rate, Value: total} }
func gauge(value float64) Reading {
	return Reading{Name: waiting, Peer: "a.example", Kind: Gauge, Value: value}
}

// points are the values of a series by their time after noon.
func (b *bench) points(name string, from, to, step time.Duration) string {
	b.t.Helper()
	answer, err := b.Read(b.t.Context(), Query{Series: []string{name}, From: noon.Add(from), To: noon.Add(to), Step: step})
	if err != nil {
		b.t.Fatal(err)
	}
	var out []string
	for _, point := range answer.Lines[0].Points {
		out = append(out, fmt.Sprintf("%s:%.7g", cmp.Or(strings.TrimSuffix(point.Time.Sub(noon).String(), "0s"), "0m"), point.Value))
	}
	return strings.Join(out, " ")
}

func (b *bench) want(name string, from, to, step time.Duration, want string) {
	b.t.Helper()
	if got := b.points(name, from, to, step); got != want {
		b.t.Errorf("%s in steps of %s:\ngot  %s\nwant %s", name, step, got, want)
	}
}

func histogram(times ...time.Duration) latency.Snapshot {
	var h latency.Histogram
	for _, took := range times {
		h.Observe(took)
	}
	return h.Snapshot()
}

func TestAMinuteHasTheRateTheValueAndTheP99(t *testing.T) {
	b := newBench(t)
	times := func(all ...time.Duration) Reading {
		return Reading{Name: replies, Kind: P99, Times: histogram(all...)}
	}
	b.minute(rate(1000), gauge(5), times(time.Second))
	b.minute(rate(1600), gauge(7), times(time.Second, time.Minute))
	b.minute(rate(1600), gauge(0), times(time.Second, time.Minute))
	// The first sample has nothing to compare with, and the p99 is only of what
	// came in the minute: 50 s is the largest that a histogram tells.
	b.want(taken, 0, time.Hour, time.Minute, "2m:10 3m:0")
	b.want(waiting, 0, time.Hour, time.Minute, "2m:7 3m:0")
	b.want(replies, 0, time.Hour, time.Minute, "2m:50")
}

// The first value after a start is for more or less than a minute. Whoever adds up the
// values by the minute has all that came.
func TestTheFirstMinuteOfARun(t *testing.T) {
	for _, passed := range []time.Duration{30 * time.Second, 47 * time.Second, 90 * time.Second} {
		got := values(map[string]Reading{taken: rate(100)}, []Reading{rate(700)}, passed)
		if len(got) != 1 || got[0].value != 10 {
			t.Errorf("600 more in %v give %+v; want 10 a second", passed, got)
		}
	}
	// A timer that is far too late is no such minute.
	if got := values(map[string]Reading{taken: rate(100)}, []Reading{rate(700)}, 10*time.Minute); got[0].value != 1 {
		t.Errorf("600 more in ten minutes give %+v; want 1 a second", got)
	}
}

func TestARestartBeginsAgainAtZero(t *testing.T) {
	b := newBench(t)
	b.minute(rate(0))
	b.minute(rate(600))
	b.close()
	b.History = b.start(b.options.Path)
	b.minute(rate(90))
	b.minute(rate(150))
	b.want(taken, 0, time.Hour, time.Minute, "2m:10 4m:1")
}

// A counter that is lower than before counts something else.
func TestACounterThatFallsHasNoRate(t *testing.T) {
	b := newBench(t)
	b.minute(rate(600))
	b.minute(rate(60))
	b.minute(rate(120))
	b.want(taken, 0, time.Hour, time.Minute, "3m:1")
}

func TestAClockThatJumps(t *testing.T) {
	total := 0.0
	more := func() Reading { total += 60; return rate(total) }
	b := newBench(t)
	b.minute(more())
	for range 9 {
		b.minute(more())
	}
	// Set forward: the rate is of the time that passed, not of the clock.
	b.wall = b.wall.Add(20 * time.Minute)
	b.minute(more())
	b.want(taken, 0, time.Hour, time.Minute, "2m:1 3m:1 4m:1 5m:1 6m:1 7m:1 8m:1 9m:1 10m:1 31m:1")
	// Set back: the minutes come again, and the new values replace the old ones.
	b.wall = b.wall.Add(-28 * time.Minute)
	total += 60
	b.minute(more())
	b.want(taken, 0, time.Hour, time.Minute, "2m:1 3m:1 4m:2 5m:1 6m:1 7m:1 8m:1 9m:1 10m:1 31m:1")
	b.want(taken, 0, time.Hour, time.Hour, "0m:1.1")
}

// A clock that is wrong for a moment does not cost the history.
func TestAClockThatIsYearsOffForAMoment(t *testing.T) {
	for _, off := range []time.Duration{5 * 365 * 24 * time.Hour, -5 * 365 * 24 * time.Hour} {
		b := newBench(t)
		b.fill(0, 60)
		b.wall = b.wall.Add(off)
		b.minute(rate(1))
		b.minute(rate(2))
		b.wall = b.wall.Add(-off)
		b.minute(rate(3))
		if n := b.rows("minutes"); n < 55 || n > 63 {
			t.Errorf("off by %s: %d of 60 minutes are left", off, n)
		}
		b.close()
	}
}

// fill writes minutes of a rate of 1 and a gauge that counts them, from the
// minute first on, without a sample for each.
func (b *bench) fill(first, minutes int) {
	b.t.Helper()
	if err := b.open(b.t.Context()); err != nil {
		b.t.Fatal(err)
	}
	for i := range minutes {
		values := []value{{Reading: rate(0), value: 1}, {Reading: gauge(0), value: float64(first + i)}}
		b.wall = noon.Add(time.Duration(first+i)*time.Minute + 30*time.Second)
		if err := b.write(b.t.Context(), b.wall, values); err != nil {
			b.t.Fatal(err)
		}
	}
}

func (b *bench) rows(table string) (n int) {
	b.t.Helper()
	if err := b.db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		b.t.Fatal(err)
	}
	return n
}

func TestAPeerThatComesAndGoes(t *testing.T) {
	peer := func(total float64) Reading {
		return Reading{Name: `gonn_outbound_replies_total{peer="b.example",result="accepted"}`, Peer: "b.example", Kind: Rate, Value: total}
	}
	b := newBench(t)
	b.minute(rate(0))
	b.minute(rate(60), peer(0))
	b.minute(rate(120), peer(60))
	b.minute(rate(180))
	b.minute(rate(240), peer(6000)) // Back, with what it had meanwhile.
	b.minute(rate(300), peer(6120))
	b.want(peer(0).Name, 0, time.Hour, time.Minute, "3m:1 6m:2")
	b.want(taken, 0, time.Hour, time.Minute, "2m:1 3m:1 4m:1 5m:1 6m:1")

	series, err := b.Series(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := []Series{{taken, Rate, ""}, {peer(0).Name, Rate, "b.example"}}
	if !slices.Equal(series, want) {
		t.Errorf("the series are %v, want %v", series, want)
	}
}

func TestAnHourHasTheMeanTheLastValueAndTheHighestP99(t *testing.T) {
	b := newBench(t)
	if err := b.open(t.Context()); err != nil {
		t.Fatal(err)
	}
	for i, v := range []struct{ rate, gauge, p99 float64 }{{1, 10, 0.5}, {2, 30, 3}, {6, 20, 1}} {
		err := b.write(t.Context(), noon.Add(time.Duration(i)*time.Minute), []value{
			{rate(0), v.rate}, {gauge(0), v.gauge}, {Reading{Name: replies, Kind: P99}, v.p99}})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []time.Duration{5 * time.Minute, time.Hour, 24 * time.Hour} {
		b.wall = noon.Add(time.Hour)
		for name, want := range map[string]float64{taken: 3, waiting: 20, replies: 3} {
			answer, err := b.Read(t.Context(), Query{Series: []string{name}, From: noon, To: noon.Add(time.Hour), Step: step})
			if err != nil {
				t.Fatal(err)
			}
			if points := answer.Lines[0].Points; len(points) != 1 || points[0].Value != want {
				t.Errorf("%s in steps of %s has %v, want one point of %g", name, step, points, want)
			}
		}
	}
}

func TestSteps(t *testing.T) {
	b := newBench(t)
	b.fill(0, 3*60)
	for _, c := range []struct {
		from, step, want time.Duration
		points           int
	}{
		{0, 0, time.Minute, 180},
		{0, 90 * time.Second, 2 * time.Minute, 90},
		{time.Hour, time.Hour, time.Hour, 2},
		{0, 90 * time.Minute, 90 * time.Minute, 2},
		// Minutes are not kept that long, so these are hours.
		{-72 * time.Hour, time.Minute, time.Hour, 3},
		{-72 * time.Hour, 90 * time.Minute, 2 * time.Hour, 2},
	} {
		answer, err := b.Read(t.Context(), Query{Series: []string{waiting, "gonn_nothing"}, From: noon.Add(c.from), To: b.wall, Step: c.step})
		if err != nil {
			t.Fatal(err)
		}
		if answer.Step != c.want || len(answer.Lines) != 2 || len(answer.Lines[0].Points) != c.points {
			t.Errorf("from %s in steps of %s: %d points in steps of %s, want %d in steps of %s",
				c.from, c.step, len(answer.Lines[0].Points), answer.Step, c.points, c.want)
		}
		if known, unknown := answer.Lines[0].Series, answer.Lines[1]; known != (Series{waiting, Gauge, "a.example"}) ||
			unknown.Name != "gonn_nothing" || unknown.Kind != "" || len(unknown.Points) > 0 {
			t.Errorf("the lines are of %v and %v", known, unknown)
		}
	}
}

func TestTheEndOfEachPeriod(t *testing.T) {
	b := newBench(t)
	b.fill(0, 10)
	b.fill(48*60, 5)
	b.want(waiting, 0, 49*time.Hour, time.Minute, "5m:5 6m:6 7m:7 8m:8 9m:9 48h0m:2880 48h1m:2881 48h2m:2882 48h3m:2883 48h4m:2884")
	if n := b.rows("minutes"); n != 10 {
		t.Errorf("%d minutes are in the file, want 10", n)
	}

	b = newBench(t)
	for _, first := range []int{0, 90 * 24} {
		for hour := range 4 {
			b.fill((first+hour)*60, 1)
		}
	}
	b.want(waiting, 0, 91*24*time.Hour, time.Hour, "2160h0m:129600 2161h0m:129660 2162h0m:129720 2163h0m:129780")
	if n := b.rows("hours"); n != 4 {
		t.Errorf("%d hours are in the file, want 4", n)
	}
}

// The name of a series goes with its last value.
func TestASeriesWithoutValuesIsForgotten(t *testing.T) {
	b := newBench(t)
	b.fill(0, 1)
	old := gauge(0)
	old.Name = "gonn_old"
	if err := b.write(t.Context(), b.wall, []value{{old, 1}}); err != nil {
		t.Fatal(err)
	}
	for hour := 1; hour < 90*24+3; hour += 20 {
		b.fill(hour*60, 1)
	}
	for hour := 90*24 + 3; hour < 90*24+6; hour++ {
		b.fill(hour*60, 1)
	}
	series, err := b.Series(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if want := []Series{{taken, Rate, ""}, {waiting, Gauge, "a.example"}}; !slices.Equal(series, want) {
		t.Errorf("the series are %v, want %v", series, want)
	}
}

func TestTheLimitLeavesOutThePeersWithTheLeastTraffic(t *testing.T) {
	b := newBench(t)
	sample := func(minute int) (all []Reading) {
		for i := range 300 {
			name := fmt.Sprintf("peer%03d", i)
			all = append(all,
				Reading{Name: "gonn_a{peer=" + name + "}", Peer: name, Kind: Rate, Value: float64(minute * i)},
				Reading{Name: "gonn_b{peer=" + name + "}", Peer: name, Kind: Gauge, Value: 1},
				Reading{Name: "gonn_c{peer=" + name + "}", Peer: name, Kind: Gauge, Value: 1},
				Reading{Name: "gonn_d{peer=" + name + "}", Peer: name, Kind: Gauge, Value: 1})
		}
		return append(all, rate(float64(minute)))
	}
	b.minute(sample(1)...)
	b.minute(sample(2)...)
	series, err := b.Series(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// 249 whole peers fit beside the site's one.
	if len(series) != 1+249*4 {
		t.Fatalf("%d series are kept, want %d", len(series), 1+249*4)
	}
	for _, s := range series {
		if s.Peer != "" && s.Peer < "peer051" {
			t.Fatalf("%s is kept, and a peer with more traffic is not", s.Name)
		}
	}
	if !slices.Contains(series, Series{taken, Rate, ""}) {
		t.Error("the site's own series is not kept")
	}
}

// A peer that takes nothing has the least traffic, and is one to warn of.
func TestTheLimitKeepsWhatWarningsNeedOfEveryPeer(t *testing.T) {
	var readings []Reading
	for i := range 200 {
		peer := fmt.Sprintf("peer%03d", i)
		readings = append(readings,
			Reading{Name: "taken " + peer, Peer: peer, Kind: Rate, Needed: true, Value: float64(i)},
			Reading{Name: "rest " + peer, Peer: peer, Kind: Gauge}, Reading{Name: "more " + peer, Peer: peer, Kind: Gauge})
	}
	kept := map[string]bool{}
	for _, reading := range within(readings, 301) {
		kept[reading.Name] = true
	}
	for i := range 200 {
		peer, busy := fmt.Sprintf("peer%03d", i), i >= 150
		if !kept["taken "+peer] || kept["rest "+peer] != busy || kept["more "+peer] != busy {
			t.Errorf("%s: %t, %t, %t", peer, kept["taken "+peer], kept["rest "+peer], kept["more "+peer])
		}
	}
	if len(kept) != 300 {
		t.Errorf("%d readings are kept", len(kept))
	}
}

func damage(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, bytes.Repeat([]byte("no database "), 1000), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestADamagedFileIsSetAside(t *testing.T) {
	newer := func(t *testing.T, path string) {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec("CREATE TABLE other (a); PRAGMA user_version = 99"); err != nil {
			t.Fatal(err)
		}
	}
	for name, spoil := range map[string]func(*testing.T, string){"damaged": damage, "of another version": newer} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			spoil(t, b.options.Path)
			spoiled, err := os.ReadFile(b.options.Path)
			if err != nil {
				t.Fatal(err)
			}
			for i := range 3 {
				b.minute(rate(float64(60 * i)))
			}
			b.want(taken, 0, time.Hour, time.Minute, "2m:1 3m:1")
			if kept, err := os.ReadFile(b.options.Path + asideSuffix); err != nil || !bytes.Equal(kept, spoiled) {
				t.Errorf("the file is not set aside: %v", err)
			}
			if n := strings.Count(b.log.String(), "set aside"); n != 1 {
				t.Errorf("%d lines in the log, want 1:\n%s", n, b.log)
			}
		})
	}
}

// Damage that shows only while gonn runs: in a value, or in a page of the file.
func TestDamageFoundLater(t *testing.T) {
	b := newBench(t)
	b.fill(0, 3)
	if _, err := b.db.Exec("UPDATE minutes SET data = x'01' WHERE at = (SELECT min(at) FROM minutes)"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Read(t.Context(), Query{Series: []string{taken}, From: noon, To: b.wall}); !errors.Is(err, errDamaged) {
		t.Fatalf("Read returns %v", err)
	}
	b.minute(rate(0))
	b.minute(rate(60))
	b.want(taken, 0, time.Hour, time.Minute, "4m:1")
	if n := strings.Count(b.log.String(), "set aside"); n != 1 {
		t.Errorf("%d lines in the log, want 1:\n%s", n, b.log)
	}
}

func TestAFileThatCannotBeWritten(t *testing.T) {
	b := newBench(t)
	path := b.options.Path
	if err := os.Mkdir(path, 0o700); err != nil { // Nothing can open this.
		t.Fatal(err)
	}
	for i := range 90 {
		b.minute(rate(float64(60 * i)))
	}
	if n := strings.Count(b.log.String(), "cannot be written"); n != 2 {
		t.Errorf("%d lines in the log for 90 minutes, want 2:\n%s", n, b.log)
	}
	if _, err := b.Read(t.Context(), Query{}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Read returns %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	b.minute(rate(5940))
	b.minute(rate(6000))
	b.want(taken, time.Hour, 2*time.Hour, time.Minute, "1h31m:10 1h32m:1")
	if n := strings.Count(b.log.String(), "goes on"); n != 1 {
		t.Errorf("%d lines say that it goes on, want 1:\n%s", n, b.log)
	}
}

// What a file has that is not a number would break a chart.
func TestOnlyNumbersAreKept(t *testing.T) {
	b := newBench(t)
	b.minute(gauge(1))
	b.minute(gauge(math.NaN()))
	b.minute(gauge(math.Inf(1)))
	b.minute(gauge(4))
	b.want(waiting, 0, time.Hour, time.Minute, "4m:4")
}

// The switch starts and stops the goroutine's work, and never waits for it: the
// daemon holds its mutex then, which a sample may need.
func TestTheSwitch(t *testing.T) {
	path := filepath.Join(t.TempDir(), Filename)
	var daemon sync.Mutex
	sampled := make(chan struct{}, 10)
	h := Start(t.Context(), Options{Path: path, Sample: func(context.Context) []Reading {
		daemon.Lock()
		defer daemon.Unlock()
		sampled <- struct{}{}
		return nil
	}})
	defer h.Stop()
	is := func(want error) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
			_, err := h.Series(t.Context())
			if errors.Is(err, want) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("Series returns %v, want %v", err, want)
			}
		}
	}
	is(ErrUnavailable)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("there is a file although the history is off: %v", err)
	}

	daemon.Lock()
	h.SetEnabled(true)
	is(nil)
	h.SetEnabled(false)
	h.SetEnabled(true)
	h.SetEnabled(false)
	daemon.Unlock()
	is(ErrUnavailable)
	<-sampled
	h.SetEnabled(true)
	<-sampled
	is(nil)
	h.Stop()
	is(ErrUnavailable)
}

// Samples are taken in the middle of a minute, so that none has two and none has
// none when a timer is a little off.
func TestTheNextSample(t *testing.T) {
	for at, want := range map[time.Duration]time.Duration{
		0: 90 * time.Second, 29 * time.Second: 61 * time.Second, 30 * time.Second: 60 * time.Second, 59 * time.Second: 31 * time.Second,
	} {
		if got := untilNext(noon.Add(at)); got != want {
			t.Errorf("%s after the full minute the next sample is in %s, want %s", at, got, want)
		}
	}
}
