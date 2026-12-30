package tests

import (
	"net/http"
	"strings"
	"testing"
)

// Two faults of a disk that leave the state at running. The log names the store whose
// sync hangs, once, and the overview has a buffer and a queue that failed.
func TestTheOverviewHasFaultsThatLoseArticles(t *testing.T) {
	t.Parallel()
	s := newAdmissionSite(t)
	b := openAdminBrowser(t, s.binary, s.site)
	overview := func() string {
		t.Helper()
		return b.call(http.StatusOK, "GET", "/admin/api/attention", "")
	}
	if got := overview(); got != `{"items":[]}`+"\n" && got != `{"items":[]}` {
		t.Fatalf("the overview before the faults: %s", got)
	}

	setFaults(t, s.site, "sync cycbuff:default hold")
	accepted := s.change(t, "cycbuff:default", "held")
	waitLogLines(t, s.log, "WARN sync takes long store=cycbuff:default")
	accepted()
	if line := s.admission(); line != "running" {
		t.Errorf("admission while a sync hangs: %s; want running", line)
	}
	setFaults(t, s.site)
	s.waitRounds(2)
	expectLogged(t, s, "sync takes long", 1)

	// The queue first, since a failed buffer takes no more articles for it.
	setFaults(t, s.site, "sync queue:down fail")
	s.change(t, "queue:down", "queue-fails")()
	waitLogLines(t, s.log, "ERROR sync failed store=queue:down")
	setFaults(t, s.site, "write cycbuff:default EIO")
	offerOnce(t, s, "<buffer-fails@example.net>", 436)
	waitLogLines(t, s.log, "ERROR sync failed store=cycbuff:default")
	// A list can be five seconds old.
	waitUntil(t, "the failed buffer and queue on the overview", func() (bool, any) {
		got := overview()
		return strings.Contains(got, `"name":"buffer-failed","severity":"urgent","about":{"kind":"buffer","name":"default"}`) &&
			strings.Contains(got, `"name":"queue-failed","severity":"warning","about":{"kind":"peer","name":"down"}`), got
	})
	if line := s.admission(); !strings.HasPrefix(line, "running") {
		t.Errorf("admission with a failed buffer: %s; want running", line)
	}
}
