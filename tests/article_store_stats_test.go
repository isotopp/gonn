package tests

import (
	"context"
	"errors"
	"os"
	"strconv"
	"testing"
	"time"
)

// gonn stats shows what the article store writes: articles grow its log, and
// the start after that brings the log into a table. It answers also while a
// full disk holds a filing.
func TestArticleStoreStatistics(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_MIN_FREE", "0")
	s := newFaultSite(t)
	stats := func() string {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), daemonGuard())
		defer cancel()
		return socketStats(t, ctx, s.site)
	}
	number := func(name string) int {
		t.Helper()
		n, err := strconv.Atoi(statsLine(t, stats(), "article store "+name+" bytes"))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	number("compaction debt") // a number, whatever it is

	size, logged := number("size"), number("log written")
	const articles = 20
	s.feed("counted", articles, 0, 0, "grows the store\r\n")
	// The name of an article alone has 20 bytes.
	if after := number("log written"); after < logged+20*articles {
		t.Errorf("%d articles took the bytes of the log from %d to %d", articles, logged, after)
	}
	if after := number("size"); after < size+20*articles {
		t.Errorf("%d articles took the size from %d to %d", articles, size, after)
	}

	s.stop()
	s.start()
	if flushed := number("flush written"); flushed == 0 {
		t.Error("the start brought no table to disk")
	}

	s.feed("after-the-start", 1, 0, 0, "gives the new log its first bytes\r\n")
	conn, reader := dialIHAVEPeer(t, s.binary, s.site)
	defer conn.Close()
	setFaults(t, s.site, "write articles ENOSPC")
	const id = "<held-for-stats@example.net>"
	sendNNTPCommand(t, conn, reader, "IHAVE "+id, 335)
	writeArticle(t, conn, ihaveArticle(id, "local.carried", time.Now(), "", "waits for space\r\n"))
	// The reply cannot come before there is space. Give it a moment in which
	// it would, so that the write is held by the time the statistics are read.
	if err := conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if line, err := reader.Peek(1); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("the article was answered on a full disk: %q, %v", line, err)
	}
	for _, name := range []string{"log written", "flush written", "size"} {
		if number(name) == 0 {
			t.Errorf("%s is 0 while a write is held", name)
		}
	}
	if err := conn.SetReadDeadline(time.Now().Add(daemonGuard())); err != nil {
		t.Fatal(err)
	}
	setFaults(t, s.site)
	expectNNTPResponse(t, reader, 235)
}
