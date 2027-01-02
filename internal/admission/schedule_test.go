package admission

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/journal"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/storage"
)

func TestScheduledExpiryUsesLocalTimeAndReschedules(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	local := time.FixedZone("server local", -5*60*60)
	first := time.Date(2026, time.November, 29, 3, 13, 30, 0, local)

	type timer struct {
		delay time.Duration
		fire  chan time.Time
	}
	armed := make(chan timer, 4)
	ran := make(chan time.Time, 1)
	changed := make(chan struct{}, 1)
	done := make(chan error, 1)
	var now atomic.Pointer[time.Time]
	now.Store(&first)
	var schedule atomic.Value
	schedule.Store(site.DefaultExpiryTime)
	clock := expiryClock{
		now: func() time.Time { return *now.Load() },
		timer: func(delay time.Duration) (<-chan time.Time, func()) {
			next := timer{delay: delay, fire: make(chan time.Time, 1)}
			armed <- next
			return next.fire, func() {}
		},
	}
	go func() {
		done <- runDailyExpiry(ctx, changed, clock,
			func() string { return schedule.Load().(string) },
			func(at time.Time) { ran <- at })
	}()

	readTimer := func() timer {
		t.Helper()
		select {
		case next := <-armed:
			return next
		case <-ctx.Done():
			t.Fatal("scheduler did not arm another timer")
			return timer{}
		}
	}
	initial := readTimer()
	if initial.delay != 30*time.Second {
		t.Fatalf("initial delay = %s; want 30s to local 03:14", initial.delay)
	}
	fired := first.Add(initial.delay)
	now.Store(&fired)
	initial.fire <- fired
	select {
	case at := <-ran:
		if !at.Equal(fired) {
			t.Fatalf("expiry executed at %s; want %s", at, fired)
		}
	case <-ctx.Done():
		t.Fatal("scheduled expiry did not run")
	}
	if next := readTimer(); next.delay != 24*time.Hour {
		t.Fatalf("daily delay = %s; want 24h", next.delay)
	}
	schedule.Store("04:05")
	changed <- struct{}{}
	if next := readTimer(); next.delay != 51*time.Minute {
		t.Fatalf("delay after configuration change = %s; want 51m", next.delay)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Publishing article settings wakes the scheduler only when the time of
// the daily run changed, as the daemon did before the scheduler moved here.
func TestPublishArticlesReschedulesExpiryOnlyWhenItsTimeChanges(t *testing.T) {
	a := New(Options{Articles: site.ArticleSettings{ExpireAt: site.DefaultExpiryTime}})
	woken := func() bool {
		select {
		case <-a.expiryChanged:
			return true
		default:
			return false
		}
	}
	a.PublishArticles(site.ArticleSettings{ExpireAt: site.DefaultExpiryTime, MaxBytes: 1 << 20})
	if woken() {
		t.Fatal("unchanged expiry time woke the scheduler")
	}
	a.PublishArticles(site.ArticleSettings{ExpireAt: "04:05"})
	if !woken() {
		t.Fatal("changed expiry time did not wake the scheduler")
	}
}

// failingDelivery is outbound delivery whose queues cannot be expired.
type failingDelivery struct{ noDelivery }

func (failingDelivery) ExpireQueues(time.Time) (int, error) {
	return 0, errors.New("queue fixture fails")
}

// mendedDelivery fails until it works.
type mendedDelivery struct {
	failingDelivery
	works bool
}

func (d *mendedDelivery) ExpireQueues(now time.Time) (int, error) {
	if d.works {
		return 0, nil
	}
	return d.failingDelivery.ExpireQueues(now)
}

// A scheduled run logs that it finished, with what it removed, or that it
// did not, so an operator can see that expiry runs, and counts so. A run that the
// daemon's stop cuts short does neither.
func TestScheduledExpirySaysHowItEnded(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	db := articlestest.Open(t, t.TempDir(), articles.Options{})
	controls, err := metadata.Open(t.Context(), filepath.Join(t.TempDir(), metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	defer controls.Close()
	entries := journal.New(controls, nil)
	stopped, stop := context.WithCancel(t.Context())
	stop()
	for _, c := range []struct {
		name       string
		ctx        context.Context
		delivery   Delivery
		ok, failed int64
		want       string
	}{
		{"finished", t.Context(), noDelivery{}, 1, 0, `level=INFO msg="scheduled expiry finished" result="cleared 0 body references, 0 weeks of history, 0 queued deliveries, and 0 ownership records"`},
		{"failed", t.Context(), failingDelivery{}, 0, 1, `level=WARN msg="scheduled expiry incomplete" error="queue fixture fails" progress=`},
		{"stopped", stopped, noDelivery{}, 0, 0, ""},
	} {
		buf.Reset()
		a := New(Options{
			Articles: site.DefaultArticleSettings(), History: db, Delivery: c.delivery,
			Storage: storage.Fixed(storage.Configuration{}, nil, db), Controls: controls, Journal: entries,
		})
		a.scheduledExpiry(c.ctx, time.Now())
		if got := buf.String(); !strings.Contains(got, c.want) || c.want == "" && got != "" {
			t.Errorf("%s: logged %q, want %q", c.name, got, c.want)
		}
		if got := a.Counters().Expiries; got.OK != c.ok || got.Failed != c.failed || got.LastFailed.IsZero() != (c.failed == 0) {
			t.Errorf("%s: counted %+v", c.name, got)
		}
	}

	// Whoever runs it by hand after a failure ends the failure, but only if that run ends
	// well. The counts are of the daily runs.
	delivery := &mendedDelivery{}
	a := New(Options{
		Articles: site.DefaultArticleSettings(), History: db, Delivery: delivery,
		Storage: storage.Fixed(storage.Configuration{}, nil, db), Controls: controls,
	})
	if _, err := a.Expire(t.Context(), time.Now()); err == nil || a.Counters().Expiries != (counters.Expiries{}) {
		t.Errorf("a run by hand that failed: %v, counted %+v", err, a.Counters().Expiries)
	}
	a.inbound.Expired(time.Now(), errors.New("queue fixture fails"))
	if _, err := a.Expire(t.Context(), time.Now()); err == nil || a.Counters().Expiries.LastFailed.IsZero() {
		t.Errorf("a second one: %v, counted %+v", err, a.Counters().Expiries)
	}
	delivery.works = true
	if _, err := a.Expire(t.Context(), time.Now()); err != nil || a.Counters().Expiries != (counters.Expiries{Failed: 1}) {
		t.Errorf("one that ended well: %v, counted %+v", err, a.Counters().Expiries)
	}

	// Only the one that failed is in the journal.
	entries.Start()()
	got, err := controls.Journal(t.Context(), metadata.JournalFilter{Limit: 5})
	if err != nil || len(got) != 1 || got[0].Kind != metadata.OwnEntry || got[0].By != "gonn" || got[0].Action != "operator.expire" ||
		got[0].Error != "queue fixture fails" {
		t.Errorf("entered %+v, %v", got, err)
	}
}
