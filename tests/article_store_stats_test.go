package tests

import (
	"context"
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
	const id = "<held-for-stats@example.net>"
	reply := holdFiling(t, s.site, func() string { return feedOne(conn, reader, id) })
	for _, name := range []string{"log written", "flush written", "size"} {
		if number(name) == 0 {
			t.Errorf("%s is 0 while a write is held", name)
		}
	}
	expectNoReply(t, reply, time.Millisecond)
	setFaults(t, s.site)
	awaitReply(t, reply, "235")
}
