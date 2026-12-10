package queue_test

import (
	"context"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"gonn/internal/queue"
)

func benchmarkEnqueue(b *testing.B, parallel bool) {
	store, err := queue.Open(context.Background(), filepath.Join(b.TempDir(), "outbound.sqlite"))
	if err != nil {
		b.Fatal(err)
	}
	defer store.Close()
	var next atomic.Int64
	enqueue := func() {
		now := time.Now()
		id := fmt.Sprintf("<%d@bench>", next.Add(1))
		if err := store.Enqueue(context.Background(), id, now, now.Add(-7*24*time.Hour)); err != nil {
			b.Error(err)
		}
	}
	if !parallel {
		for b.Loop() {
			enqueue()
		}
		return
	}
	b.SetParallelism(8)
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			enqueue()
		}
	})
}

func BenchmarkEnqueue(b *testing.B)         { benchmarkEnqueue(b, false) }
func BenchmarkEnqueueParallel(b *testing.B) { benchmarkEnqueue(b, true) }
