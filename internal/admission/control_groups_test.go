package admission_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/spool"
)

// filedIn returns the groups an article is filed in.
func (s *transferSite) filedIn(id string) []string {
	s.t.Helper()
	_, found := articlestest.Lookup(s.t, s.history, id)
	if found == nil {
		return nil
	}
	var names []string
	for _, membership := range found.Memberships {
		names = append(names, membership.Group)
	}
	return names
}

// A newgroup, rmgroup, checkgroups or cancel is filed in the control group of
// its command and not in the groups it names (RFC 5537 section 3.7). Other
// articles stay in theirs, and what is accepted does not change: a control
// group is not a carried one.
func TestControlMessagesAreFiledInControlGroups(t *testing.T) {
	s := newTransferSite(t)
	const both = transferGroup + "," + transferModeratedGroup
	const approved = "Approved: mod@example.net\r\n"
	for i, test := range []struct {
		newsgroups, headers string
		want                []string
	}{
		{transferGroup, "Control: cancel <gone@example.net>\r\n", []string{"control.cancel"}},
		{transferGroup + ",other.group", "Control: CANCEL\t<gone@example.net>\r\n", []string{"control.cancel"}},
		{transferGroup, "Control: cancel\r\n", []string{"control.cancel"}},
		{transferGroup, "Control: newgroup local.new\r\n", []string{"control.newgroup"}},
		{both, approved + "Control: rmgroup local.old\r\n", []string{"control.rmgroup"}},
		{both, approved + "Control: checkgroups local #1\r\n", []string{"control.checkgroups"}},
		{transferGroup, "Control: sendsys\r\n", []string{transferGroup}},
		{transferGroup, "Supersedes: <gone@example.net>\r\n", []string{transferGroup}},
		{transferGroup + ",control.cancel", "", []string{transferGroup}},
		{both, "Control: cancel <gone@example.net>\r\n", nil},
		{"control.cancel", "Control: cancel <gone@example.net>\r\n", nil},
		{"control.cancel", "", nil},
		{"other.group", "Control: newgroup other.group\r\n", nil},
	} {
		id := "<" + string(rune('a'+i)) + "@example.net>"
		want := counters.TransferAccepted
		if test.want == nil {
			want = counters.TransferRejected
		}
		if got, err := s.fileIn(test.newsgroups, id, s.date("Date", 0)+test.headers); got != want {
			t.Errorf("%s %q: %v, %v; want %v", test.newsgroups, test.headers, got, err, want)
		}
		if got := s.filedIn(id); !slices.Equal(got, test.want) {
			t.Errorf("%s %q is filed in %q; want %q", test.newsgroups, test.headers, got, test.want)
		}
	}
}

// offers records the groups by which peers are chosen for each article.
type offers struct {
	discardDelivery
	newsgroups []string
}

func (o *offers) Enqueue(_ string, parsed article.Parsed, _ spool.Token, _ time.Time) {
	o.newsgroups = append(o.newsgroups, strings.Join(parsed.Newsgroups, ","))
}

// A cancel in a control group withdraws its target, and peers are offered it
// by the groups that it names.
func TestCancelInItsControlGroupWorks(t *testing.T) {
	offered := &offers{}
	s := newTransferSiteWith(t, t.TempDir(), articles.Options{}, offered)
	const target = "<target@example.net>"
	for _, step := range [][2]string{{target, ""}, {"<cancel@example.net>", "Control: cancel " + target + "\r\n"}} {
		if got, err := s.fileIn(transferGroup+",other.group", step[0], s.date("Date", 0)+step[1]); got != counters.TransferAccepted {
			t.Fatalf("%s: %v, %v", step[0], got, err)
		}
	}
	if known, found := articlestest.Lookup(t, s.history, target); !known || found != nil {
		t.Errorf("the target is known %t, and is %+v; want it withdrawn", known, found)
	}
	if want := []string{transferGroup + ",other.group", transferGroup + ",other.group"}; !slices.Equal(offered.newsgroups, want) {
		t.Errorf("offered by %q; want %q", offered.newsgroups, want)
	}
}

// makeBuffer makes a cycbuff for a site in dir, which newTransferSiteIn opens.
func makeBuffer(t *testing.T, dir, name string, size int64) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "storage"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := spool.Create(filepath.Join(dir, "storage", name+".cycbuff"), size); err != nil {
		t.Fatal(err)
	}
}

// The operator can give the cancels a buffer of their own.
func TestCancelsInABufferOfTheirOwn(t *testing.T) {
	dir := t.TempDir()
	makeBuffer(t, dir, "cancels", 1<<20)
	const config = "buffers:\n  - {name: default, size: 1MiB}\n  - {name: cancels, size: 1MiB}\n" +
		"metabufs:\n  - {name: default, members: [default]}\n  - {name: cancels, members: [cancels]}\n" +
		"rules:\n  - {name: cancels, groups: control.cancel, to: cancels}\n  - {name: default, groups: '*', to: default}\n"
	if err := os.WriteFile(filepath.Join(dir, "storage.yaml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newTransferSiteIn(t, dir, articles.Options{})
	buffer := func(id, headers string) [16]byte {
		t.Helper()
		if got, err := s.file(id, s.date("Date", 0)+headers); got != counters.TransferAccepted {
			t.Fatalf("%s: %v, %v", id, got, err)
		}
		_, found := articlestest.Lookup(t, s.history, id)
		return found.Token.BufferID
	}
	article, newgroup := buffer("<article@example.net>", ""), buffer("<newgroup@example.net>", "Control: newgroup local.new\r\n")
	if cancel := buffer("<cancel@example.net>", "Control: cancel <gone@example.net>\r\n"); cancel == article || newgroup != article {
		t.Errorf("buffers of an article %x, a newgroup %x and a cancel %x", article, newgroup, cancel)
	}
}
