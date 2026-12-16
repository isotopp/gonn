package admission_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"gonn/internal/counters"
)

// RFC 5537 section 3.7 step 5: a serving agent rejects an article without
// Approved whose Newsgroups names a moderated group. This holds for the
// whole article, also when it is crossposted, and for control messages
// (section 5.3 for cancel, 5.2.1 for newgroup). The refusal counts as
// rejected, is logged with its reason, and files nothing, so an approved
// copy is accepted later. The log has at most one line per peer per minute
// at INFO, and the others at DEBUG.
func TestFileRejectsUnapprovedArticlesInModeratedGroups(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	s := newTransferSite(t)
	date := s.date("Date", 0)
	const approved = "Approved: Moderator <mod@example.net>\r\n"
	const reason = "no Approved header for moderated group " + transferModeratedGroup
	const crosspost = transferGroup + "," + transferModeratedGroup
	for i, c := range []struct {
		id, newsgroups, headers string
	}{
		{"<missing@example.net>", transferModeratedGroup, ""},
		{"<empty@example.net>", transferModeratedGroup, "Approved: \r\n"},
		{"<invalid@example.net>", transferModeratedGroup, "Approved: yes\r\n"},
		{"<crosspost@example.net>", crosspost, ""},
		{"<cancel@example.net>", transferModeratedGroup, "Control: cancel <target@example.net>\r\n"},
		{"<newgroup@example.net>", transferModeratedGroup, "Control: newgroup local.new\r\n"},
	} {
		// The clock moves on 20 seconds each time, so the first and the
		// fourth are a minute apart.
		level := "level=DEBUG"
		if i%3 == 0 {
			level = "level=INFO"
		}
		got, err := s.fileIn(c.newsgroups, c.id, date+c.headers)
		if got != counters.TransferRejected || err == nil || err.Error() != reason {
			t.Errorf("%s: %v (%v), want rejected with %q", c.id, got, err, reason)
		}
		if known, kerr := s.history.Known(t.Context(), c.id); kerr != nil || known {
			t.Errorf("%s: known in history = %v (%v) after the refusal", c.id, known, kerr)
		}
		logged := false
		for line := range strings.Lines(buf.String()) {
			logged = logged || strings.Contains(line, level) && strings.Contains(line, "no Approved header for moderated group") &&
				strings.Contains(line, "group="+transferModeratedGroup) && strings.Contains(line, "message-id="+c.id)
		}
		if !logged {
			t.Errorf("%s not logged at %s with its reason:\n%s", c.id, level, buf.String())
		}

		// The approved copy has the same Message-ID, and the same Control.
		headers := approved
		if strings.HasPrefix(c.headers, "Control:") {
			headers += c.headers
		}
		if got, err := s.fileIn(c.newsgroups, c.id, date+headers); got != counters.TransferAccepted {
			t.Errorf("%s approved: %v (%v), want accepted", c.id, got, err)
		}
		s.now = s.now.Add(20 * time.Second)
	}
	snapshot := s.service.Counters()
	if snapshot.Accepted != 6 || snapshot.Rejected != 6 {
		t.Fatalf("accepted %d, rejected %d, want 6 and 6", snapshot.Accepted, snapshot.Rejected)
	}
}

// Only a moderated group the site carries needs Approved: the site does
// not know whether any other group is moderated.
func TestFileAcceptsUnapprovedArticlesElsewhere(t *testing.T) {
	s := newTransferSite(t)
	for _, c := range []struct{ id, newsgroups, headers string }{
		{"<unmoderated@example.net>", transferGroup, ""},
		{"<unmoderated-invalid@example.net>", transferGroup, "Approved: yes\r\n"},
		{"<not-carried@example.net>", transferGroup + ",other.moderated", ""},
	} {
		if got, err := s.fileIn(c.newsgroups, c.id, s.date("Date", 0)+c.headers); got != counters.TransferAccepted {
			t.Errorf("%s: %v (%v), want accepted", c.id, got, err)
		}
	}
}
