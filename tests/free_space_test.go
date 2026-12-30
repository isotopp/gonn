package tests

import (
	"strings"
	"testing"
	"time"
)

// gonn pauses admission while a filesystem holding the article store,
// metadata.sqlite or a peer queue has less than GONN_MIN_FREE free (T-09 of the durability
// epic). Each sync round checks; the first round that finds enough space
// everywhere resumes admission. These tests fake the free space with the
// space fault of a gonnfaults build, so they do not depend on the disk the
// tests run on, apart from the real free space of the stores the fault
// leaves alone, which must be above the default 1 GiB.

// Reported free space, around the default GONN_MIN_FREE of 1 GiB.
const (
	lowSpace    = "104857600"  // 100 MiB, enough for the article store itself
	atMinimum   = "1073741824" // 1 GiB, enough to go on taking articles, and not to begin again
	plentySpace = "2147483648" // 2 GiB
)

func TestLowSpacePausesAdmissionUntilSpaceReturns(t *testing.T) {
	t.Parallel()
	for _, store := range []string{"articles", "metadata", "queue:down"} {
		t.Run(store, func(t *testing.T) {
			t.Parallel()
			s := newAdmissionSite(t)
			if lines := waitLogLines(t, s.log, "INFO runtime settings"); len(lines) != 1 || !strings.Contains(lines[0], "min-free=1073741824") {
				t.Fatalf("want the default GONN_MIN_FREE in the runtime settings, got:\n%s", strings.Join(lines, "\n"))
			}
			expectAdmission(t, s, "running")

			setFaults(t, s.site, "space "+store+" "+lowSpace)
			// The first round that starts after the change pauses.
			s.waitRounds(3)
			expectAdmission(t, s, "low_space", "reason: low free space", "100 MiB free, below 1 GiB")
			paused := "WARN admission state changed state=low_space"
			lines := waitLogLines(t, s.log, paused)
			if len(lines) != 1 || !strings.Contains(lines[0], s.site) || !strings.Contains(lines[0], "100 MiB free") {
				t.Fatalf("want one warning naming the filesystem and its free space, got:\n%s", strings.Join(s.log.lines(), "\n"))
			}

			// Offers are deferred and posts refused.
			conn, reader := dialIHAVEPeer(t, s.binary, s.site)
			defer conn.Close()
			sendNNTPCommand(t, conn, reader, "IHAVE <while-low@example.net>", 436)
			sendNNTPCommand(t, conn, reader, "CHECK <while-low@example.net>", 431)
			// An ID no article may have is refused, not deferred.
			sendNNTPCommand(t, conn, reader, "CHECK <x.y>", 438)
			news, read := s.newsreader()
			defer news.Close()
			awaitReply(t, startPost(t, news, read, readerPostText("<post-while-low@submit.example.net>", "", "refused")), "441")

			// Readers, expiry and delivery keep working, so expiry can
			// free space.
			browseLines(t, news, read, "ARTICLE "+warmUp, "220")
			if out := s.control("storage", "expire"); !strings.HasPrefix(out, "cleared ") {
				t.Fatalf("storage expire while low on space: %s", out)
			}
			s.control("peer", "resume", "down", "outbound")
			waitDelivered(t, s, warmUp)

			// Later rounds keep the pause without logging it again, also with a little
			// more space.
			setFaults(t, s.site, "space "+store+" "+atMinimum)
			s.waitRounds(3)
			expectAdmission(t, s, "low_space", "1 GiB free, gonn goes on at 1.1 GiB")
			expectLogged(t, s, paused, 1)

			// Raising the reported space resumes admission within one
			// round.
			setFaults(t, s.site, "space "+store+" "+plentySpace)
			s.waitRounds(3)
			expectAdmission(t, s, "running")
			resumed := "INFO admission state changed state=running"
			lines = waitLogLines(t, s.log, resumed)
			if len(lines) != 1 || !strings.Contains(lines[0], "from=low_space") || !strings.Contains(lines[0], s.site) || !strings.Contains(lines[0], "2 GiB free") {
				t.Fatalf("want one info line naming the filesystem and its free space, got:\n%s", strings.Join(s.log.lines(), "\n"))
			}
			const id = "<after-low@example.net>"
			offerArticle(t, conn, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", "admitted again\r\n"), 235)
			s.waitRounds(3)
			expectLogged(t, s, paused, 1)
			expectLogged(t, s, resumed, 1)
		})
	}
}

func TestLowSpaceDoesNotEndFailed(t *testing.T) {
	t.Parallel()
	s := newAdmissionSite(t)
	setFaults(t, s.site, "sync articles fail")
	s.feed("failing", 1, 0, 0, "its sync fails\r\n")
	waitAdmission(t, s, "failed")
	setFaults(t, s.site, "space articles "+lowSpace)
	s.waitRounds(3)
	setFaults(t, s.site, "space articles "+plentySpace)
	s.waitRounds(3)
	expectAdmission(t, s, "failed", "reason: article store failed")
	expectLogged(t, s, "state=low_space", 0)
	expectLogged(t, s, "state=running", 0)
}

func TestMinFreeZeroIgnoresTheSpaceHook(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_MIN_FREE", "0")
	s := newAdmissionSite(t)
	if lines := waitLogLines(t, s.log, "INFO runtime settings"); len(lines) != 1 || !strings.Contains(lines[0], "min-free=0") {
		t.Fatalf("want GONN_MIN_FREE=0 in the runtime settings, got:\n%s", strings.Join(lines, "\n"))
	}
	setFaults(t, s.site, "space metadata 0", "space queue:down 0")
	s.waitRounds(3)
	expectAdmission(t, s, "running")
	s.feed("no-check", 2, 0, 0, "admitted without a free-space check\r\n")
	expectLogged(t, s, "admission state changed", 0)
}
