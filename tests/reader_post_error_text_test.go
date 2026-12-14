package tests

import (
	"strings"
	"testing"
)

// A reader post that fails in storage gets fixed text, and the details go
// only to the log (S5 of the security review, US-06). The faults are out
// of space, which defers only that filing and leaves the site running, so
// the reply comes from the storage path and not from a failed admission
// state.
func TestReaderPostStorageFailureRevealsNoDetail(t *testing.T) {
	t.Parallel()
	for _, store := range []string{"cycbuff:default", "metadata"} {
		t.Run(store, func(t *testing.T) {
			s := newPostFaultSite(t)
			conn, read := s.newsreader()
			defer conn.Close()

			setFaults(t, s.site, "write "+store+" ENOSPC")
			id := "<error-text-" + strings.ReplaceAll(store, ":", "-") + "@example.net>"
			reply := awaitReply(t, startPost(t, conn, read, readerPostText(id, "", "fails in storage\r\n")), "441")
			if reply != "441 Posting temporarily unavailable\r\n" {
				t.Errorf("reply %q; want the fixed 441 text", reply)
			}
			for _, detail := range []string{s.site, "/", "cycbuff", "buffer", "metadata", "sqlite", "SQLite", "space", "disk"} {
				if strings.Contains(reply, detail) {
					t.Errorf("reply %q reveals %q", reply, detail)
				}
			}
			// The log keeps the detail the reply leaves out.
			if lines := waitLogLines(t, s.log, "local post deferred"); len(lines) != 1 || !strings.Contains(lines[0], "no space left on device") {
				t.Errorf("want one logged deferral with its cause:\n%s", strings.Join(s.log.lines(), "\n"))
			}

			setFaults(t, s.site)
			awaitReply(t, startPost(t, conn, read, readerPostText(id, "", "stored once the fault is lifted\r\n")), "240")
		})
	}
}
