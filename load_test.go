package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestTransitLoad streams articles into a real daemon over TLS and reports
// the accepted rate. It runs only when GONN_LOAD_ARTICLES is set, for example:
//
//	GONN_LOAD_ARTICLES=20000 GONN_LOAD_CONNS=4 go test -mod=vendor -run TestTransitLoad -v .
//
// The daemon inherits the environment, so GONN_* runtime settings apply.
// GONN_LOAD_BODY sets the body size in bytes (default 2048).
func TestTransitLoad(t *testing.T) {
	articles := loadSetting(t, "GONN_LOAD_ARTICLES", 0)
	if articles == 0 {
		t.Skip("set GONN_LOAD_ARTICLES to run the transit load test")
	}
	conns := loadSetting(t, "GONN_LOAD_CONNS", 1)
	bodySize := loadSetting(t, "GONN_LOAD_BODY", 2048)
	binary, site, stop := startStreamingTestSite(t)
	defer stop()
	controlTestCommand(t, binary, site, true, "storage", "buffer", "add", "load", "--size", "1GiB")
	controlTestCommand(t, binary, site, true, "storage", "rule", "set", "all", "--groups", "*", "--to", "load")
	controlTestCommand(t, binary, site, true, "storage", "sync")

	body := strings.Repeat(strings.Repeat("x", 70)+"\r\n", max(1, bodySize/72))
	now := time.Now()
	type stream struct {
		wire  string
		count int
	}
	streams := make([]stream, conns)
	for i := range articles {
		id := fmt.Sprintf("<load-%d@example.net>", i)
		s := &streams[i%conns]
		s.wire += streamingTestArticle(id, ihaveArticle(id, "local.carried", now, "", body))
		s.count++
	}

	type result struct {
		accepted int
		other    map[string]int
		finished time.Duration
	}
	results := make([]result, conns)
	var ready, start sync.WaitGroup
	start.Add(1)
	var done sync.WaitGroup
	var began time.Time
	for i := range conns {
		conn, reader := dialIHAVEPeer(t, binary, site)
		defer conn.Close()
		if err := conn.SetDeadline(time.Time{}); err != nil {
			t.Fatal(err)
		}
		writeStreamingTestCommands(t, conn, "MODE STREAM\r\n")
		expectNNTPResponse(t, reader, 203)
		ready.Add(1)
		done.Go(func() {
			go func() {
				ready.Done()
				start.Wait()
				out := bufio.NewWriterSize(conn, 256<<10)
				if _, err := out.WriteString(streams[i].wire); err == nil {
					_ = out.Flush()
				}
			}()
			results[i].other = make(map[string]int)
			for range streams[i].count {
				line, err := reader.ReadString('\n')
				if err != nil {
					t.Errorf("connection %d: %v after %d replies", i, err, results[i].accepted)
					return
				}
				if strings.HasPrefix(line, "239 ") {
					results[i].accepted++
				} else {
					results[i].other[line[:3]]++
				}
			}
			results[i].finished = time.Since(began)
		})
	}
	ready.Wait()
	began = time.Now()
	start.Done()
	done.Wait()
	elapsed := time.Since(began)

	accepted := 0
	var finished []string
	for i, r := range results {
		accepted += r.accepted
		finished = append(finished, r.finished.Round(time.Millisecond).String())
		if len(r.other) != 0 {
			t.Errorf("connection %d: unexpected replies %v", i, r.other)
		}
	}
	rate := float64(accepted) / elapsed.Seconds()
	t.Logf("%d of %d articles accepted over %d connections in %v: %.0f articles/s, %.1f MB/s",
		accepted, articles, conns, elapsed.Round(time.Millisecond), rate, rate*float64(len(body))/1e6)
	t.Logf("connections finished after %s", strings.Join(finished, ", "))
	if accepted != articles {
		t.Fatalf("accepted %d of %d articles", accepted, articles)
	}
}

func loadSetting(t *testing.T, name string, fallback int) int {
	t.Helper()
	value, set := os.LookupEnv(name)
	if !set {
		return fallback
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 {
		t.Fatalf("%s must be a non-negative integer, not %q", name, value)
	}
	return n
}
