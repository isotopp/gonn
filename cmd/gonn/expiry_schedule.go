package main

import (
	"context"
	"log/slog"
	"time"

	"gonn/internal/sitefile"
	"gonn/internal/storage"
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

// watchWrappedBuffers runs a wrap sweep pass every
// storage.WrapSweepInterval until ctx ends.
func (s *controlServer) watchWrappedBuffers(ctx context.Context) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		sweeper := s.storage.NewWrapSweeper()
		ticker := time.NewTicker(storage.WrapSweepInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if cleared, err := s.sweepWrapped(ctx, sweeper); err != nil && ctx.Err() == nil {
					slog.Warn("sweep overwritten articles", "cleared", cleared, "error", err)
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// sweepWrapped runs one wrap sweep pass, then removes the cycbuffs marked
// for automatic removal that have become ready. It skips a pass while
// daily expiry runs, since that clears the same references.
func (s *controlServer) sweepWrapped(ctx context.Context, sweeper *storage.WrapSweeper) (int64, error) {
	if !s.expiryMu.TryLock() {
		return 0, nil
	}
	defer s.expiryMu.Unlock()
	total, err := sweeper.Pass(ctx)
	if err != nil {
		return total, err
	}
	s.mu.Lock()
	s.storage.Lock()
	s.removeMarkedBuffers(ctx)
	s.storage.Unlock()
	s.mu.Unlock()
	return total, nil
}

func (s *controlServer) watchExpiry(ctx context.Context) func() {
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
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.cfg.Articles.ExpireAt
		}
		run := func(now time.Time) {
			result, err := s.expire(ctx, now)
			if err != nil && ctx.Err() == nil {
				slog.Warn("scheduled expiry incomplete", "error", err, "progress", result.String())
			}
		}
		if err := runDailyExpiry(ctx, s.expiryChanged, clock, schedule, run); err != nil {
			slog.Warn("schedule article expiry", "error", err)
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
