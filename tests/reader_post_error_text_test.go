package tests

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// A reader post that fails in storage gets fixed text, and the details go
// only to the log (S5 of the security review, US-06). The faults are out
// of space, which defers only that filing and leaves the site running, so
// the reply comes from the storage path and not from a failed admission
// state.
func TestReaderPostStorageFailureRevealsNoDetail(t *testing.T) {
	t.Parallel()
	for store, fault := range map[string]string{"cycbuff:default": "write cycbuff:default ENOSPC", "articles": "space articles 0"} {
		t.Run(store, func(t *testing.T) {
			setDaemonEnv(t, "GONN_MIN_FREE", "0")
			s := newPostFaultSite(t)
			conn, read := s.newsreader()
			defer conn.Close()

			// The article store looks at the free space twice a second, so
			// post until one gets the code.
			posts := 0
			postUntil := func(code string) (id, reply string) {
				waitUntil(t, "a post to get "+code, func() (bool, any) {
					posts++
					id = fmt.Sprintf("<error-text-%d@example.net>", posts)
					select {
					case reply = <-startPost(t, conn, read, readerPostText(id, "", "fails in storage\r\n")):
					case <-time.After(daemonGuard()):
						t.Fatal("no reply to a post")
					}
					return strings.HasPrefix(reply, code+" "), reply
				})
				return id, reply
			}
			setFaults(t, s.site, fault)
			id, reply := postUntil("441")
			if reply != "441 Posting temporarily unavailable\r\n" {
				t.Errorf("reply %q; want the fixed 441 text", reply)
			}
			for _, detail := range []string{s.site, "/", "cycbuff", "buffer", "metadata", "sqlite", "SQLite", "article store", "pebble", "space", "disk"} {
				if strings.Contains(reply, detail) {
					t.Errorf("reply %q reveals %q", reply, detail)
				}
			}
			// The log keeps the detail the reply leaves out.
			if lines := waitLogLines(t, s.log, "local post deferred"); len(lines) != 1 || !strings.Contains(lines[0], "no space left on device") {
				t.Errorf("want one logged deferral with its cause:\n%s", strings.Join(s.log.lines(), "\n"))
			}

			setFaults(t, s.site)
			postUntil("240")
			// The failed post left nothing, so its Message-ID can be used.
			awaitReply(t, startPost(t, conn, read, readerPostText(id, "", "stored once the fault is lifted\r\n")), "240")
		})
	}
}
