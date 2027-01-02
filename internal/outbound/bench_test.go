package outbound_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/peers"
)

// BenchmarkSlowDownstream delivers a backlog to a downstream that takes a
// millisecond for each command and handles each connection on one thread. It
// reports articles/s over one connection and over several:
//
//	go test -mod=vendor -run '^$' -bench SlowDownstream -benchtime 3x ./internal/outbound
func BenchmarkSlowDownstream(b *testing.B) {
	const articles = 2000
	for _, mode := range []string{"IHAVE", "streaming"} {
		for _, connections := range []peers.Connections{1, 4} {
			b.Run(fmt.Sprintf("%s/connections=%d", mode, connections), func(b *testing.B) {
				var delivering time.Duration
				for b.Loop() {
					h := newHarness(b, harnessOptions{window: 256, connections: connections})
					h.addMany(articles)
					m := newMarket(mode == "streaming")
					m.breaks = func(string) bool {
						time.Sleep(time.Millisecond) // Pacing: the downstream's work.
						return false
					}
					m.serve(h, 10)
					m.release()
					began := time.Now()
					h.start()
					m.wait(b, "every article", func() bool { return len(m.taken) == articles })
					delivering += time.Since(began)
					h.stop()
				}
				b.ReportMetric(articles*float64(b.N)/delivering.Seconds(), "articles/s")
			})
		}
	}
}
