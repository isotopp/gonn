package admission

import (
	"context"
	"log/slog"
	"time"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/sitefile"
)

// nextExpiryRun chooses a future local wall-clock occurrence. A date without
// the requested minute, such as an hour skipped for daylight saving, is skipped.
func nextExpiryRun(now time.Time, at string) (time.Time, error) {
	parsed, err := sitefile.ParseExpiryTime(at)
	if err != nil {
		return time.Time{}, err
	}
	hour, minute, _ := parsed.Clock()
	for day := now; ; day = day.AddDate(0, 0, 1) {
		year, month, date := day.Date()
		candidate := time.Date(year, month, date, hour, minute, 0, 0, now.Location())
		if candidate.Hour() == hour && candidate.Minute() == minute && candidate.After(now) {
			return candidate, nil
		}
	}
}

type expiryClock struct {
	now   func() time.Time
	timer func(time.Duration) (<-chan time.Time, func())
}

func runDailyExpiry(ctx context.Context, changed <-chan struct{}, clock expiryClock, schedule func() string, run func(time.Time)) error {
	for ctx.Err() == nil {
		spec := schedule()
		start := clock.now()
		next, err := nextExpiryRun(start, spec)
		if err != nil {
			return err
		}
		fire, stop := clock.timer(next.Sub(start))
		select {
		case <-ctx.Done():
			stop()
			return nil
		case <-changed:
			stop()
		case <-fire:
			stop()
			now := clock.now()
			if !now.Before(next) && schedule() == spec {
				run(now)
			}
		}
	}
	return nil
}

// scheduledExpiry is one daily run. It logs and counts how the run ended, so an
// operator can see that it happened. A run cut short by the daemon's stop
// does neither.
func (a *Service) scheduledExpiry(ctx context.Context, now time.Time) {
	result, err := a.Expire(ctx, now)
	if ctx.Err() == nil {
		a.inbound.Expired(a.now(), err)
	}
	switch {
	case ctx.Err() != nil:
	case err != nil:
		slog.Warn("scheduled expiry incomplete", "error", err, "progress", result.String())
		a.enterOwn(control.Request{Action: "operator.expire"}, result.String(), err)
	default:
		slog.Info("scheduled expiry finished", "result", result.String())
	}
}

// WatchExpiry runs Expire every day at the local time the published
// article settings name (ExpireAt). When PublishArticles changes that
// time, the next run is scheduled again. The returned function stops the
// scheduler and waits for it.
func (a *Service) WatchExpiry(ctx context.Context) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		clock := expiryClock{
			now: time.Now,
			timer: func(delay time.Duration) (<-chan time.Time, func()) {
				timer := time.NewTimer(delay)
				return timer.C, func() { timer.Stop() }
			},
		}
		schedule := func() string {
			a.settingsMu.Lock()
			defer a.settingsMu.Unlock()
			return a.articles.ExpireAt
		}
		if err := runDailyExpiry(ctx, a.expiryChanged, clock, schedule, func(now time.Time) { a.scheduledExpiry(ctx, now) }); err != nil {
			slog.Warn("schedule article expiry", "error", err)
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
