package admission_test

import (
	"fmt"
	"net/textproto"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/checkgroups"
	"github.com/isotopp/gonn/internal/counters"
)

// acceptCheckgroups finishes an accepted checkgroups with the body given,
// posted at date.
func (s *reviewSite) acceptCheckgroups(id, control string, date time.Time, body string) {
	s.t.Helper()
	headers := textproto.MIMEHeader{"Control": {control}, "From": {"Hierarchy Admin <admin@example.net>"}}
	parsed := article.Parsed{MessageID: id, Headers: headers, PostedAt: date}
	raw := []byte("Message-ID: " + id + "\r\nControl: " + control + "\r\n\r\n" + body)
	s.service.Finish(s.t.Context(), admission.Article{Parsed: parsed, Raw: raw}, admission.Committed{Result: counters.TransferAccepted})
	s.advance(time.Second)
}

func (s *reviewSite) script(id string) string {
	s.t.Helper()
	script, err := s.service.CheckgroupsScript(s.t.Context(), []string{id}, "/usr/local/bin/gonn")
	if err != nil {
		s.t.Fatal(err)
	}
	return script
}

// A checkgroups is listed with its scope and serial, once per scope; a
// scope the site carries no group in is marked new, and comes after the others. A newer
// serial replaces it and an older one is ignored.
func TestCheckgroupsIsListedPerScope(t *testing.T) {
	s := newReviewSite(t, 100)
	s.carry("comp.lang.go")
	day := time.Unix(1740000000, 0)
	s.acceptCheckgroups("<cg1@example.net>", "checkgroups comp #5", day, "comp.lang.go\tGo\r\ncomp.lang.c\tC\r\n")
	s.acceptCheckgroups("<news@example.net>", "checkgroups", day, "news.admin\tAdmin\r\nnews.groups\tGroups (Moderated)\r\n")
	s.acceptCheckgroups("<cg0@example.net>", "checkgroups comp #4", day.Add(time.Hour), "comp.lang.go\tGo\r\n")
	want := "pending: 2 of at most 100\n" +
		"<cg1@example.net>\tcheckgroups comp #5\tnot checked\n" +
		"<news@example.net>\tcheckgroups news (new to this site: news)\tnot checked\n"
	if got := s.list(); got != want {
		t.Fatalf("list = %q, want %q", got, want)
	}
	s.acceptCheckgroups("<cg2@example.net>", "checkgroups comp #6", day, "comp.lang.go\tGo\r\n")
	want = "pending: 2 of at most 100\n" +
		"<cg2@example.net>\tcheckgroups comp #6\tnot checked\n" +
		"<news@example.net>\tcheckgroups news (new to this site: news)\tnot checked\n"
	if got := s.list(); got != want {
		t.Fatalf("list after a newer serial = %q, want %q", got, want)
	}
	s.carry("news.admin")
	if got := s.list(); !strings.Contains(got, "<news@example.net>\tcheckgroups news\tnot checked\n") {
		t.Fatalf("news is still marked new: %q", got)
	}
}

// A body over the limits, or a Control header that is not a valid
// checkgroups, is not listed.
func TestCheckgroupsNotListed(t *testing.T) {
	s := newReviewSite(t, 100)
	s.carry("comp.lang.go")
	day := time.Unix(1740000000, 0)
	huge := strings.Repeat("comp.lang.go\tGo\r\n", checkgroups.DefaultMaxBodyLines+1)
	s.acceptCheckgroups("<huge@example.net>", "checkgroups comp", day, huge)
	s.acceptCheckgroups("<bad@example.net>", "checkgroups comp #x", day, "comp.lang.go\tGo\r\n")
	s.acceptCheckgroups("<empty@example.net>", "checkgroups", day, "$bad\r\n")
	if got := s.list(); got != "pending: 0 of at most 100\n" {
		t.Fatalf("list = %q", got)
	}
}

// The checkgroups limits of Options replace the defaults: a body over
// the line limit is not listed, and the group lists of all pending
// checkgroups stay within the size cap, which the warning names.
func TestCheckgroupsLimitsFromOptions(t *testing.T) {
	logged := captureLog(t)
	s := newReviewSite(t, 100)
	s.checkgroups = checkgroups.Limits{Lines: 2}
	s.checkgroupsCap = 38
	s.start(100)
	day := time.Unix(1740000000, 0)
	// Stored with their descriptions, as 24 bytes, within the cap, but 3 lines.
	s.acceptCheckgroups("<three@example.net>", "checkgroups d", day, "d.one\tx\r\nd.two\tx\r\nd.six\tx\r\n")
	s.acceptCheckgroups("<a@example.net>", "checkgroups a", day, "a.one\tx\r\na.two\tx\r\n")   // 16 bytes stored
	s.acceptCheckgroups("<b@example.net>", "checkgroups b", day, "b.one\tx\r\nb.three\tx\r\n") // 18 bytes, 34 in all
	s.acceptCheckgroups("<c@example.net>", "checkgroups c", day, "c.one\tx\r\n")               // 8 bytes, 42 in all
	if got := s.list(); got != "pending: 2 of at most 100\n"+
		"<a@example.net>\tcheckgroups a (new to this site: a)\tnot checked\n"+
		"<b@example.net>\tcheckgroups b (new to this site: b)\tnot checked\n" {
		t.Fatalf("list = %q", got)
	}
	if logged.count("pending checkgroups exceed their size cap") != 1 || logged.count(" cap-bytes=38 ") != 1 {
		t.Fatal("want one size warning naming cap-bytes=38")
	}
}

// The script holds the differences inside the scope, printing it changes
// nothing, approve refuses a checkgroups and names the command, and
// ignoring it dismisses it.
func TestCheckgroupsScriptAndReview(t *testing.T) {
	s := newReviewSite(t, 100)
	for _, name := range []string{"comp.lang.go", "comp.old", "misc.kept"} {
		s.carry(name)
	}
	s.acceptCheckgroups("<cg@example.net>", "checkgroups comp", time.Unix(1740000000, 0),
		"comp.lang.go\tGo (Moderated)\r\ncomp.new\tNew\r\ncomp.bad$name\tx\r\n")
	before := s.groupFile()
	script := s.script("<cg@example.net>")
	site, err := filepath.Abs(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"SITE=${GONN_SITE:-'" + site + "'}\n", "GONN=${GONN:-'/usr/local/bin/gonn'}\n",
		"# Scope: comp\n", "# Serial: none\n", "# Sender: Hierarchy Admin <admin@example.net>\n",
		"# Message-ID: <cg@example.net>\n", "# Skipped lines: 1 ",
		"# Changes: 1 to add, 1 to remove, 1 to re-moderate, 1 to describe\n",
		"<<'EOF'\nadd comp.new unmoderated New\nremove comp.old\nmoderate comp.lang.go true\ndescribe comp.lang.go Go\nEOF\n",
		"\"$GONN\" group control approve --applied --site \"$SITE\" '<cg@example.net>'\n",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %q:\n%s", want, script)
		}
	}
	if strings.Contains(script, "misc.kept") || strings.Contains(script, "WARNING") {
		t.Errorf("script names a group outside the scope or warns:\n%s", script)
	}
	if s.groupFile() != before || !strings.Contains(s.list(), "<cg@example.net>") {
		t.Fatal("printing the script changed the site")
	}
	_, err = s.service.ReviewControl(t.Context(), []string{"<cg@example.net>"}, true)
	if err == nil || !strings.Contains(err.Error(), "gonn group control checkgroups") {
		t.Fatalf("approve = %v", err)
	}
	if s.groupFile() != before || !strings.Contains(s.list(), "<cg@example.net>") || strings.Contains(s.list(), "applied checkgroups") {
		t.Fatal("a refused approve changed the site")
	}
	if _, err := s.service.CheckgroupsScript(t.Context(), []string{"<missing@example.net>"}, "gonn"); err == nil {
		t.Fatal("script for a missing entry")
	}
	s.accept("<ng@example.net>", "newgroup comp.other")
	if _, err := s.service.CheckgroupsScript(t.Context(), []string{"<ng@example.net>"}, "gonn"); err == nil ||
		!strings.Contains(err.Error(), "not a checkgroups") {
		t.Fatalf("script for a newgroup = %v", err)
	}
	if _, err := s.service.ReviewControl(t.Context(), []string{"<cg@example.net>"}, false); err != nil {
		t.Fatal(err)
	}
	if got := s.list(); strings.Contains(got, "<cg@example.net>") {
		t.Fatalf("ignored checkgroups still listed: %q", got)
	}
}

// A new hierarchy is warned of in the script.
func TestCheckgroupsScriptWarnsOfNewHierarchy(t *testing.T) {
	s := newReviewSite(t, 100)
	s.carry("comp.lang.go")
	s.acceptCheckgroups("<cg@example.net>", "checkgroups de comp #3", time.Unix(1740000000, 0), "de.alt\tx\r\ncomp.lang.go\tGo\r\n")
	script := s.script("<cg@example.net>")
	for _, want := range []string{"# Scope: comp de\n", "# Serial: 3\n", "# WARNING: this site carries no group in de;",
		"<<'EOF'\nadd de.alt unmoderated x\ndescribe comp.lang.go Go\nEOF\n"} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %q:\n%s", want, script)
		}
	}
}

// Once the pending checkgroups' group lists reach the size cap, a further
// checkgroups is not listed and one warning naming the cap is logged a
// minute; a replacement that fits is still listed.
func TestCheckgroupsSizeCapWarnsOncePerMinute(t *testing.T) {
	logged := captureLog(t)
	s := newReviewSite(t, 1000)
	// Each body stores about 1 MB: 1,000 names of 1,000 bytes.
	bodyFor := func(scope string, length int) string {
		var body strings.Builder
		for i := range 1000 {
			name := fmt.Sprintf("%s.g%04d", scope, i)
			body.WriteString(name + strings.Repeat("x", length-len(name)) + "\tx\r\n")
		}
		return body.String()
	}
	const scopes = 70
	for i := range scopes {
		scope := fmt.Sprintf("h%02d", i)
		s.acceptCheckgroups("<"+scope+"@example.net>", "checkgroups "+scope, time.Unix(1740000000, 0), bodyFor(scope, 1000))
	}
	listed := strings.Count(s.list(), "\tcheckgroups ")
	if listed >= scopes || listed < 60 {
		t.Fatalf("%d of %d checkgroups listed", listed, scopes)
	}
	const warning = "pending checkgroups exceed their size cap, checkgroups are not listed"
	if n := logged.count(warning); n != 1 {
		t.Fatalf("%d size warnings, want 1", n)
	}
	if logged.count("pending control list full") != 0 {
		t.Fatal("the count warning was logged for the size cap")
	}
	s.advance(time.Minute)
	s.acceptCheckgroups("<late@example.net>", "checkgroups late", time.Unix(1740000000, 0), bodyFor("late", 1000))
	if n := logged.count(warning); n != 2 {
		t.Fatalf("%d size warnings a minute later, want 2", n)
	}
	// A smaller replacement for a listed scope fits.
	s.acceptCheckgroups("<h00-again@example.net>", "checkgroups h00", time.Unix(1740000001, 0), bodyFor("h00", 500))
	if !strings.Contains(s.list(), "<h00-again@example.net>\tcheckgroups h00 (new to this site: h00)\tnot checked\n") {
		t.Fatal("a replacement that fits was not listed")
	}
}

// A checkgroups for more hierarchies than a real one has is not read. The log says so in
// one line, which does not have them all.
func TestCheckgroupsForTooManyHierarchies(t *testing.T) {
	s := newReviewSite(t, 100)
	logged := captureLog(t)
	for i, test := range []struct {
		scope, body string
		listed      bool
	}{
		{"b" + different(checkgroups.MaxHierarchies-1, " ", ""), "b.c\tx\r\n", true},
		{"b" + different(checkgroups.MaxHierarchies, " ", ""), "b.c\tx\r\n", false},
		{"b" + different(checkgroups.MaxHierarchies, " !b.", ""), "b.c\tx\r\n", false},
		{"b" + strings.Repeat(" b", 2*checkgroups.MaxHierarchies), "b.c\tx\r\n", true},
		{"", different(checkgroups.MaxHierarchies+1, "", ".b\r\n"), false},
	} {
		id := fmt.Sprintf("<many-%d@example.net>", i)
		before := len(logged.String())
		s.acceptCheckgroups(id, "checkgroups "+test.scope, time.Unix(1740000000, 0), test.body)
		if listed := strings.Contains(s.list(), id); listed != test.listed {
			t.Errorf("message %d is listed: %v, want %v", i, listed, test.listed)
		}
		text := logged.String()[before:]
		if refused := strings.Contains(text, "a scope of 1001 hierarchies, more than 1000"); refused == test.listed || strings.Count(text, "\n") > 1 || len(text) > 300 {
			t.Errorf("message %d has %d bytes in the log: %.400s", i, len(text), text)
		}
	}
}
