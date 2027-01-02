package admission_test

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/counters"
)

// inDatabase runs a statement in the metadata database behind the back of the
// site.
func (s *reviewSite) inDatabase(statement string) {
	s.t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(s.dir, "metadata.sqlite"))
	if err != nil {
		s.t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(s.t.Context(), statement); err != nil {
		s.t.Fatal(err)
	}
}

// If the serial of the last checkgroups cannot be read, a genuine one is
// checked and waits for review: it may be old, but may not be lost.
func TestACheckgroupsWaitsIfTheLastOneIsNotKnown(t *testing.T) {
	s := newSignedSite(t, "de.a")
	s.inDatabase("ALTER TABLE applied_checkgroups RENAME COLUMN serial TO lost")
	id := s.send(10, "checkgroups de #5", "de.b\tB\r\n")
	s.inDatabase("ALTER TABLE applied_checkgroups RENAME COLUMN lost TO serial")
	s.wantNames("de.a")
	if got := s.list(); !strings.Contains(got, id+"\tcheckgroups de #5\tgood signature: key "+checkedKey+", but not applied: read the serial of the applied checkgroups: ") {
		t.Errorf("list:\n%s", got)
	}
	if applied, older := s.results(); applied != 0 || older != 0 {
		t.Errorf("counted %d applied, %d older", applied, older)
	}
}

// If the memory cannot be written, the older entries stay, and the log does not
// say that they are gone.
func TestTheLogNamesOnlyEntriesThatAreGone(t *testing.T) {
	logged := captureLog(t)
	s := newSignedSite(t, "de.a")
	s.advance(-2 * 3600e9)
	waits := s.take(unsigned, "newgroup de.a moderated", "")
	s.advance(2 * 3600e9)
	s.inDatabase("CREATE TRIGGER refuse BEFORE INSERT ON applied_group_controls BEGIN SELECT RAISE(ABORT, 'refused'); END")
	s.send(10, "newgroup de.a moderated", "")
	s.wantNames("de.a/m")
	if got := s.list(); !strings.Contains(got, waits) {
		t.Errorf("the older one is gone:\n%s", got)
	}
	if logged.count("genuine group control message applied") != 1 || logged.count("no-longer-pending") != 0 || logged.count("refused") == 0 {
		t.Errorf("log:\n%s", logged.data.String())
	}
}

// Content-Type and Content-Transfer-Encoding are not signed by the real
// messages. Where they change what the body says, a genuine message waits for
// review. Where they do not, or are signed, it takes effect.
func TestUnsignedHeadersDoNotChangeAGenuineMessage(t *testing.T) {
	const (
		tag       = "For your newsgroups file:"
		qp        = "Content-Transfer-Encoding: quoted-printable"
		multipart = "Content-Type: multipart/mixed; boundary=b"
		groupinfo = "Content-Type: application/news-groupinfo"
		leavesOut = "the signature leaves out "
	)
	tagged, list := lines("de.new\tFirst", "", tag, "de.new\tNew =41"), lines("de.a\tA", "de.new\tNew =41")
	for _, test := range []struct {
		name, control string
		headers       []string
		signs         string // More than Control.
		body          string
		description   string // Of de.new; "-" if it is not carried.
		doubt         string
		listed        string // The description in the list.
	}{
		{"no header", "newgroup de.new", nil, "", tagged, "New =41", "", ""},
		{"a charset", "newgroup de.new", []string{"Content-Type: text/plain; charset=utf-8", "Content-Transfer-Encoding: 8bit"}, "", tagged, "New =41", "", ""},
		{"a type that changes nothing", "newgroup de.new", []string{groupinfo}, "", lines(tag, "de.new\tNew"), "New", "", ""},
		{"quoted-printable, which plain text ignores", "newgroup de.new", []string{qp}, "", tagged, "New =41", "", ""},
		{"another description", "newgroup de.new", []string{groupinfo}, "", tagged, "-", leavesOut + "Content-Type,", "First"},
		{"decoded", "newgroup de.new", []string{groupinfo, qp}, "", lines(tag, "de.new\tNew =41"), "-", leavesOut + "Content-Type and Content-Transfer-Encoding,", "New A"},
		{"signed", "newgroup de.new", []string{groupinfo, qp}, ",content-type,Content-Transfer-Encoding", lines(tag, "de.new\tNew =41"), "New A", "", ""},
		{"only the type signed", "newgroup de.new", []string{groupinfo, qp}, ",Content-Type", lines(tag, "de.new\tNew =41"), "-", leavesOut + "Content-Transfer-Encoding,", "New A"},
		{"rmgroup", "rmgroup de.a", []string{multipart}, "", "", "-", "", ""},
		{"list", "checkgroups de", []string{"Content-Type: text/plain"}, "", list, "New =41", "", ""},
		{"list of its type", "checkgroups de", []string{"Content-Type: application/news-checkgroups"}, "", list, "New =41", "", ""},
		{"list, decoded", "checkgroups de", []string{"Content-Type: application/news-checkgroups", qp}, "", list, "-", leavesOut, ""},
		// Such a list was not even on the review list.
		{"list, made unreadable", "checkgroups de", []string{multipart}, "", list, "-", leavesOut + "Content-Type,", ""},
		{"list, unknown encoding", "checkgroups de", []string{"Content-Type: application/news-checkgroups", "Content-Transfer-Encoding: x"}, "", list, "-", leavesOut, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := newSignedSite(t, "de.a")
			s.checker.verdicts = append(s.checker.verdicts, signedAt(genuine, s.begin))
			s.acceptControl("<doubt@example.net>", test.control, append(test.headers, "X-PGP-Sig: 1 Control"+test.signs), test.body)
			description := "-"
			if group, found := s.service.Groups().Lookup("de.new"); found {
				description = group.Description
			}
			if description != test.description {
				t.Errorf("de.new is %q, want %q", description, test.description)
			}
			list, err := s.service.ListControls(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if test.doubt == "" {
				if list.Count != 0 {
					t.Errorf("it waits: %s", list.Text())
				}
				return
			}
			if list.Count != 1 || !strings.Contains(list.Pending[0].Signature.Reason, "but not applied: "+test.doubt) || list.Pending[0].Description != test.listed {
				t.Errorf("list, want %q with description %q:\n%s", test.doubt, test.listed, list.Text())
			}
		})
	}
}

// A genuine message that nobody but the review list can read as signed is kept
// also if it names no carried group.
func TestAnUnreadableListForUncarriedGroupsIsKept(t *testing.T) {
	s := newTransferSite(t)
	s.checkedBy(&gateChecker{verdict: s.signedNow()})
	raw := transferArticle("humanities.misc", "<list@example.net>", s.control("checkgroups humanities #1")+"Content-Type: multipart/mixed; boundary=b\r\n")
	raw = strings.Replace(raw, "body\r\n", "humanities.misc\tMisc\r\n", 1)
	if got, err := s.fileRaw("<list@example.net>", raw); got != counters.TransferAccepted {
		t.Fatalf("%v, %v; want accepted", got, err)
	}
	if list, err := s.service.ListControls(t.Context(), nil); err != nil || list.Count != 1 {
		t.Fatalf("list %+v, %v", list, err)
	}
}
