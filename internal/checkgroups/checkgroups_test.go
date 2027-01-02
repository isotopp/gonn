package checkgroups_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/checkgroups"
	"github.com/isotopp/gonn/internal/groups"
)

func body(lines ...string) []byte {
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func group(name string, moderated bool) groups.Group {
	return groups.Group{Name: name, Moderated: moderated}
}

func described(name string, moderated bool, description string) groups.Group {
	return groups.Group{Name: name, Moderated: moderated, Description: description}
}

// The body lists one group per line with a description (RFC 5537 §4.3);
// the " (Moderated)" suffix marks a moderated group. A description that
// breaks the character rules is dropped and counted, and the group is
// kept. Lines whose name breaks the group name rules, repeats an earlier
// line, or lies outside the scope are skipped and counted. Blank lines
// are not counted.
func TestParseBody(t *testing.T) {
	message, err := checkgroups.Parse("checkgroups comp #42", body(
		"comp.lang.go\tThe Go programming language.",
		"comp.lang.c\tThe C language. (Moderated)",
		"comp.os.linux   Linux, spaces before the description",
		"comp.std.c\t(Moderated)",
		"comp.bare",
		"",
		"comp.mod\tNot moderated (moderated)",
		"comp.Upper\tExisting names may have capitals",
		"comp.ctl\tA control \x01 character",
		"comp.inner\t(Moderated) inside (Moderated)",
		"comp.latin\tCaf\xe9 \xff",
		"comp..empty\tEmpty component",
		"comp.x$(touch owned)\tShell in the name",
		"comp.lang.go\tA repeat",
		"news.admin\tOutside the scope",
		".comp\tLeading dot",
		"\tNo name",
	), checkgroups.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	want := []groups.Group{
		described("comp.Upper", false, "Existing names may have capitals"), group("comp.bare", false),
		group("comp.ctl", false), group("comp.inner", true),
		described("comp.lang.c", true, "The C language."), described("comp.lang.go", false, "The Go programming language."),
		described("comp.latin", false, "Caf\xe9 \xff"), described("comp.mod", false, "Not moderated (moderated)"),
		described("comp.os.linux", false, "Linux, spaces before the description"), group("comp.std.c", true),
	}
	if !reflect.DeepEqual(message.Groups, want) {
		t.Errorf("groups = %+v, want %+v", message.Groups, want)
	}
	if message.Skipped != 6 {
		t.Errorf("skipped = %d, want 6", message.Skipped)
	}
	if message.InvalidDescriptions != 2 {
		t.Errorf("invalid descriptions = %d, want 2", message.InvalidDescriptions)
	}
	if message.Serial != "42" || message.Scope.String() != "comp" {
		t.Errorf("serial %q, scope %q", message.Serial, message.Scope)
	}
}

// Bare LF line ends are accepted, as is a last line without one.
func TestParseLineEnds(t *testing.T) {
	message, err := checkgroups.Parse("checkgroups", []byte("a.one\tx\na.two\tmod (Moderated)"), checkgroups.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []groups.Group{described("a.one", false, "x"), described("a.two", true, "mod")}; !reflect.DeepEqual(message.Groups, want) {
		t.Fatalf("groups = %v", message.Groups)
	}
}

// The scope comes from the Control header when it names hierarchies;
// otherwise it is the top-level hierarchies of the listed groups. A group
// is in the scope if it equals a scope hierarchy or starts with it and a
// dot, and is not in an excluded ("!") hierarchy.
func TestScope(t *testing.T) {
	for _, test := range []struct {
		control string
		body    []byte
		scope   string
		serial  string
		in, out []string
	}{
		{"checkgroups", body("comp.lang.go\tx", "news.admin\tx", "comp.os\tx"), "comp news", "",
			[]string{"comp", "comp.lang.go", "news.groups"}, []string{"compx", "comps.lang", "alt.comp", "de.comp"}},
		{"Checkgroups de.comp", body("de.comp.lang.go\tx"), "de.comp", "",
			[]string{"de.comp", "de.comp.os"}, []string{"de", "de.compx", "de.alt"}},
		{"checkgroups de !de.alt #7", body("de.comp\tx"), "!de.alt de", "7",
			[]string{"de", "de.comp", "de.alternative"}, []string{"de.alt", "de.alt.test", "alt"}},
		{"checkgroups  news\tcomp  comp  #0000000012", nil, "comp news", "12",
			[]string{"news.admin", "comp.x"}, []string{"misc"}},
		{"checkgroups #9999999999", body("a.b\tx"), "a", "9999999999", []string{"a.b"}, []string{"b"}},
		// RFC 5537 §5.2.3: no upper limit on a serial.
		{"checkgroups a #00123456789012345678901234567890", body("a.b\tx"), "a", "123456789012345678901234567890",
			[]string{"a.b"}, nil},
		{"checkgroups a #000", nil, "a", "0", []string{"a.b"}, nil},
	} {
		message, err := checkgroups.Parse(test.control, test.body, checkgroups.Limits{})
		if err != nil {
			t.Errorf("%q: %v", test.control, err)
			continue
		}
		if got := message.Scope.String(); got != test.scope || message.Serial != test.serial {
			t.Errorf("%q: scope %q serial %q, want %q %q", test.control, got, message.Serial, test.scope, test.serial)
		}
		for _, name := range test.in {
			if !message.Scope.Contains(name) {
				t.Errorf("%q: %s should be in the scope", test.control, name)
			}
		}
		for _, name := range test.out {
			if message.Scope.Contains(name) {
				t.Errorf("%q: %s should not be in the scope", test.control, name)
			}
		}
		again, err := checkgroups.ParseScope(message.Scope.String())
		if err != nil || again.String() != message.Scope.String() {
			t.Errorf("%q: scope does not round-trip: %q, %v", test.control, again, err)
		}
	}
}

// A Control header that is not a valid checkgroups, or that leaves no
// scope, makes nothing to list.
func TestParseRefuses(t *testing.T) {
	for _, control := range []string{
		"newgroup comp.lang.go",
		"checkgroupsx comp",
		"checkgroups comp #",
		"checkgroups comp #12a",
		"checkgroups #1 comp",
		"checkgroups #1 #2",
		"checkgroups comp..x",
		"checkgroups com$p",
		"checkgroups !",
		"checkgroups !comp.x",
		"checkgroups",
	} {
		if _, err := checkgroups.Parse(control, body("$bad", ""), checkgroups.Limits{}); err == nil {
			t.Errorf("%q was accepted", control)
		}
	}
	if _, err := checkgroups.ParseScope("comp !"); err == nil {
		t.Error("ParseScope accepted an empty exclusion")
	}
}

// By default a body over 1 MiB or over 20,000 lines is refused; at the
// limits it is accepted. Set limits replace the defaults.
func TestLimits(t *testing.T) {
	var lines []string
	for i := range checkgroups.DefaultMaxBodyLines {
		lines = append(lines, fmt.Sprintf("a.g%d\tx", i))
	}
	if message, err := checkgroups.Parse("checkgroups", body(lines...), checkgroups.Limits{}); err != nil || len(message.Groups) != checkgroups.DefaultMaxBodyLines {
		t.Fatalf("20,000 lines: %d groups, %v", len(message.Groups), err)
	}
	if _, err := checkgroups.Parse("checkgroups", body(append(lines, "a.more\tx")...), checkgroups.Limits{}); !errors.Is(err, checkgroups.ErrTooLarge) {
		t.Fatalf("20,001 lines: %v", err)
	}
	if _, err := checkgroups.Parse("checkgroups", body(append(lines[:1], "", "")...), checkgroups.Limits{}); err != nil {
		t.Fatalf("blank lines: %v", err)
	}

	big := []byte("a.b\t" + strings.Repeat("x", checkgroups.DefaultMaxBodyBytes-len("a.b\t\r\n")) + "\r\n")
	if len(big) != checkgroups.DefaultMaxBodyBytes {
		t.Fatalf("fixture is %d bytes", len(big))
	}
	if _, err := checkgroups.Parse("checkgroups", big, checkgroups.Limits{}); err != nil {
		t.Fatalf("1 MiB: %v", err)
	}
	if _, err := checkgroups.Parse("checkgroups", append(big, 'x'), checkgroups.Limits{}); !errors.Is(err, checkgroups.ErrTooLarge) {
		t.Fatalf("1 MiB and a byte: %v", err)
	}

	small := checkgroups.Limits{Bytes: 22, Lines: 2}
	for _, test := range []struct {
		body string
		ok   bool
	}{
		{"a.b\tx\r\na.c\tx\r\n", true},                      // 2 lines, 14 bytes
		{"a.b\tx\r\na.c\tx\r\na.d\tx\r\n", false},           // 3 lines, 21 bytes
		{"a.b\t" + strings.Repeat("x", 16) + "\r\n", true},  // 22 bytes
		{"a.b\t" + strings.Repeat("x", 17) + "\r\n", false}, // 23 bytes
	} {
		_, err := checkgroups.Parse("checkgroups", []byte(test.body), small)
		if test.ok && err != nil || !test.ok && !errors.Is(err, checkgroups.ErrTooLarge) {
			t.Errorf("%q within %+v: %v", test.body, small, err)
		}
	}
}

// Changes lists one change per difference inside the scope: adds of
// listed groups not carried, moderation changes, and removals of carried
// groups inside the scope the message does not list. Groups outside the
// scope are never named. Descriptions are compared in
// TestChangesDescriptions.
func TestChanges(t *testing.T) {
	message, err := checkgroups.Parse("checkgroups de !de.alt", body(
		"de.comp.lang.go\tx", "de.comp.os\tx (Moderated)", "de.new\tx (Moderated)", "de.same\tx", "de.alt.ignored\tx"), checkgroups.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	carried, err := groups.NewCatalogue([]groups.Group{
		described("de.comp.lang.go", true, "x"), described("de.comp.os", true, "x"), described("de.same", false, "x"),
		group("de.gone", false),
		group("de", false), group("de.alt.kept", false), group("dex.kept", false), group("comp.kept", false),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []checkgroups.Change{
		{Command: checkgroups.Add, Name: "de.new", Moderated: true, Description: "x"},
		{Command: checkgroups.Remove, Name: "de", Before: group("de", false)},
		{Command: checkgroups.Remove, Name: "de.gone", Before: group("de.gone", false)},
		{Command: checkgroups.Moderate, Name: "de.comp.lang.go", Moderated: false, Before: described("de.comp.lang.go", true, "x")},
	}
	if got := checkgroups.Changes(carried, message.Scope, message.Groups); !reflect.DeepEqual(got, want) {
		t.Fatalf("changes = %+v, want %+v", got, want)
	}
	if message.Skipped != 1 {
		t.Errorf("skipped = %d, want 1 (de.alt.ignored)", message.Skipped)
	}
}

// A checkgroups changes no control group, whether or not the catalogue or the
// message names one. Other groups in that hierarchy are like any.
func TestChangesLeaveControlGroupsAlone(t *testing.T) {
	carried, err := groups.NewCatalogue([]groups.Group{group("control.cancel", false), group("control.newgroup", false), group("control.old", false)})
	if err != nil {
		t.Fatal(err)
	}
	scope, err := checkgroups.ParseScope("control")
	if err != nil {
		t.Fatal(err)
	}
	listed := []groups.Group{described("control.newgroup", true, "x"), group("control.rmgroup", false)}
	want := []checkgroups.Change{{Command: checkgroups.Remove, Name: "control.old", Before: group("control.old", false)}}
	if got := checkgroups.Changes(carried, scope, listed); !reflect.DeepEqual(got, want) {
		t.Errorf("changes %+v; want %+v", got, want)
	}
}

// A scope hierarchy is new to the site when no carried group is in it.
func TestNewHierarchies(t *testing.T) {
	carried, err := groups.NewCatalogue([]groups.Group{group("comp.lang.go", false), group("de", false)})
	if err != nil {
		t.Fatal(err)
	}
	scope, err := checkgroups.ParseScope("comp comp.lang de de.alt news !news.x")
	if err != nil {
		t.Fatal(err)
	}
	if got := slices.Collect(checkgroups.NewCarriedSet(carried).NewIn(scope.String())); !reflect.DeepEqual(got, []string{"de.alt", "news"}) {
		t.Fatalf("new hierarchies = %v", got)
	}
}

// The script starts with set -eu and SITE, has the header, one apply
// heredoc and the ignore command, and quotes every value. Hostile text in
// the sender and the Message-ID cannot escape its quotes or comment line.
func TestScript(t *testing.T) {
	scope, err := checkgroups.ParseScope("comp")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	site := filepath.Join(dir, "my site's {dir}")
	id := "<x'`touch${IFS}owned`'$(touch${IFS}owned)@example.net>"
	script := checkgroups.Script(checkgroups.ScriptInput{
		Site: site, Binary: filepath.Join(dir, "bin", "go'nn"), MessageID: id, Scope: scope, Serial: "42",
		Date: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), Sender: "Evil\n touch owned\r; $(touch owned)",
		Skipped: 3, New: []string{"comp"},
		Comparison: checkgroups.Comparison{Changes: []checkgroups.Change{
			{Command: checkgroups.Add, Name: "comp.new", Moderated: true}, {Command: checkgroups.Add, Name: "comp.plain"},
			{Command: checkgroups.Remove, Name: "comp.old"}, {Command: checkgroups.Moderate, Name: "comp.mod", Moderated: false},
		}},
	})
	lines := strings.Split(script, "\n")
	if lines[0] != "set -eu" || lines[1] != `SITE=${GONN_SITE:-'`+strings.ReplaceAll(site, "'", `'\''`)+`'}` {
		t.Fatalf("script does not start with set -eu and SITE:\n%s", script)
	}
	for _, want := range []string{
		"# Scope: comp\n", "# Serial: 42\n", "# Message-ID: " + id + "\n", "# Skipped lines: 3",
		"# WARNING: this site carries no group in comp",
		"# Changes: 2 to add, 1 to remove, 1 to re-moderate, 0 to describe\n",
		"\"$GONN\" group apply --site \"$SITE\" <<'EOF'\nadd comp.new moderated\nadd comp.plain\nremove comp.old\nmoderate comp.mod false\nEOF\n",
		"\"$GONN\" group control approve --applied --site \"$SITE\" '<x'\\''`touch${IFS}owned`'\\''$(touch${IFS}owned)@example.net>'\n",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %q:\n%s", want, script)
		}
	}
	for _, line := range lines {
		if strings.Contains(line, "touch owned") && !strings.HasPrefix(line, "# ") {
			t.Errorf("sender escaped its comment: %q", line)
		}
	}

	// Run it with a stand-in gonn that records its arguments and stdin.
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(dir, "record")
	fake := "#!/bin/sh\nfor a in \"$@\"; do printf '[%s]' \"$a\"; done >>\"$RECORD\"\necho >>\"$RECORD\"\n" +
		"if [ \"$2\" = apply ]; then cat >>\"$RECORD\"; fi\n"
	if err := os.WriteFile(filepath.Join(dir, "bin", "go'nn"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "RECORD="+record)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sh: %v\n%s", err, output)
	}
	got, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	want := "[group][apply][--site][" + site + "]\n" +
		"add comp.new moderated\nadd comp.plain\nremove comp.old\nmoderate comp.mod false\n" +
		"[group][control][approve][--applied][--site][" + site + "][" + id + "]\n"
	if string(got) != want {
		t.Errorf("recorded:\n%s\nwant:\n%s", got, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "owned")); err == nil {
		t.Error("the script ran an injected command")
	}

	// GONN_SITE overrides the site directory.
	cmd = exec.Command("sh", "-c", script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "RECORD="+record, "GONN_SITE=/elsewhere")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sh: %v\n%s", err, output)
	}
	if got, _ := os.ReadFile(record); !strings.Contains(string(got), "[--site][/elsewhere]") {
		t.Errorf("GONN_SITE did not override the site:\n%s", got)
	}
}

// A script without a serial or anything to change says so; the new
// hierarchy warning appears only where it applies.
func TestScriptWithoutChanges(t *testing.T) {
	scope, err := checkgroups.ParseScope("comp news")
	if err != nil {
		t.Fatal(err)
	}
	script := checkgroups.Script(checkgroups.ScriptInput{
		Site: "/site", Binary: "/bin/gonn", MessageID: "<a@b>", Scope: scope, Sender: "x@example.net",
	})
	for _, want := range []string{"# Scope: comp news\n", "# Serial: none\n", "# Skipped lines: 0",
		"# Changes: 0 to add, 0 to remove, 0 to re-moderate, 0 to describe\n", "<<'EOF'\nEOF\n"} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %q:\n%s", want, script)
		}
	}
	if strings.Contains(script, "WARNING") {
		t.Errorf("script warns without a new hierarchy:\n%s", script)
	}
}

// A listed group's description goes on its add line. A carried group
// whose description differs gets a describe line, after the moderation
// changes; an unchanged one gets none, and nor does a listed group
// without a description, so a dropped description never clears one
// (RFC 5537 §5.2.3).
func TestChangesDescriptions(t *testing.T) {
	message, err := checkgroups.Parse("checkgroups local", body(
		"local.new\tA new group",
		"local.newmod\tModerated from the start (Moderated)",
		"local.bare",
		"local.changed\tThe new text",
		"local.same\tThe same text",
		"local.mod\tNow moderated and described (Moderated)",
		"local.kept\tA \x01 bad description",
		"local.first\tDescribed at last",
	), checkgroups.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	carried, err := groups.NewCatalogue([]groups.Group{
		described("local.changed", false, "The old text"), described("local.same", false, "The same text"),
		described("local.mod", false, "Old"), described("local.kept", false, "Kept"), group("local.first", false),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []checkgroups.Change{
		{Command: checkgroups.Add, Name: "local.bare"},
		{Command: checkgroups.Add, Name: "local.new", Description: "A new group"},
		{Command: checkgroups.Add, Name: "local.newmod", Moderated: true, Description: "Moderated from the start"},
		{Command: checkgroups.Moderate, Name: "local.mod", Moderated: true, Before: described("local.mod", false, "Old")},
		{Command: checkgroups.Describe, Name: "local.changed", Description: "The new text", Before: described("local.changed", false, "The old text")},
		{Command: checkgroups.Describe, Name: "local.first", Description: "Described at last", Before: group("local.first", false)},
		{Command: checkgroups.Describe, Name: "local.mod", Description: "Now moderated and described", Before: described("local.mod", false, "Old")},
	}
	got := checkgroups.Changes(carried, message.Scope, message.Groups)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("changes = %+v, want %+v", got, want)
	}
	var lines []string
	for _, change := range got {
		lines = append(lines, change.String())
	}
	wantLines := []string{
		"add local.bare",
		"add local.new unmoderated A new group",
		"add local.newmod moderated Moderated from the start",
		"moderate local.mod true",
		"describe local.changed The new text",
		"describe local.first Described at last",
		"describe local.mod Now moderated and described",
	}
	if !reflect.DeepEqual(lines, wantLines) {
		t.Fatalf("lines = %q, want %q", lines, wantLines)
	}
}

// The script carries the descriptions on its add and describe lines; a
// description that starts with "moderated" is safe behind the flag. A
// description that is not UTF-8 cannot pass group apply's JSON request,
// so it is left out: the add line goes without it, the describe line is
// dropped, and a header line names the groups. So is one that starts
// with "#", which group apply would read as a comment, and one with a character that
// acts without being seen, since the operator reads the script. Characters that a text
// may need stay.
func TestScriptDescriptions(t *testing.T) {
	scope, err := checkgroups.ParseScope("local")
	if err != nil {
		t.Fatal(err)
	}
	changes, leftOut := checkgroups.Applicable([]checkgroups.Change{
		{Command: checkgroups.Add, Name: "local.a", Description: "moderated by nobody, $(touch owned) 'quoted'"},
		{Command: checkgroups.Add, Name: "local.latin", Moderated: true, Description: "Caf\xe9"},
		{Command: checkgroups.Describe, Name: "local.b", Description: "EOF"},
		{Command: checkgroups.Describe, Name: "local.c", Description: "Stra\xdfe"},
		{Command: checkgroups.Describe, Name: "local.utf", Description: "Stra\u00dfe"},
		{Command: checkgroups.Add, Name: "local.hash", Description: "#1 group"},
		{Command: checkgroups.Describe, Name: "local.hash2", Description: "# start"},
		{Command: checkgroups.Describe, Name: "local.csharp", Description: "C# inside"},
		{Command: checkgroups.Add, Name: "local.turned", Description: "x \u202Eevil"},
		{Command: checkgroups.Describe, Name: "local.escape", Description: "x \u009B31m"},
		{Command: checkgroups.Describe, Name: "local.heart", Description: "\u2764\uFE0F, a\u00ADb\tc"},
	})
	script := checkgroups.Script(checkgroups.ScriptInput{
		Site: "/site", Binary: "/bin/gonn", MessageID: "<a@b>", Scope: scope, Serial: "123456789012345678901234567890",
		Comparison: checkgroups.Comparison{Changes: changes, LeftOut: leftOut},
	})
	for _, want := range []string{
		"# Serial: 123456789012345678901234567890\n",
		"# Changes: 4 to add, 0 to remove, 0 to re-moderate, 4 to describe\n",
		"# Descriptions left out, not UTF-8, starting with #, or with characters that cannot be seen: local.latin, local.c, local.hash, local.hash2, local.turned, local.escape\n",
		"<<'EOF'\nadd local.a unmoderated moderated by nobody, $(touch owned) 'quoted'\nadd local.latin moderated\n" +
			"describe local.b EOF\ndescribe local.utf Stra\u00dfe\nadd local.hash\ndescribe local.csharp C# inside\n" +
			"add local.turned\ndescribe local.heart \u2764\uFE0F, a\u00ADb\tc\nEOF\n",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %q:\n%s", want, script)
		}
	}
	if strings.Contains(script, "\xe9") || strings.Contains(script, "\xdf") {
		t.Errorf("script holds bytes that are not UTF-8:\n%q", script)
	}
}

// The sender is a stranger's text, and the operator reads it in a terminal.
func TestScriptShowsASafeSender(t *testing.T) {
	scope, err := checkgroups.ParseScope("local")
	if err != nil {
		t.Fatal(err)
	}
	script := checkgroups.Script(checkgroups.ScriptInput{Scope: scope, Sender: "J\u00f6 \u202Eeod\u202C \u009B31m\x1b[1m\nadd x <jo@example.org>"})
	if want := "# Sender: J\u00f6 eod 31m[1m add x <jo@example.org>\n"; !strings.Contains(script, want) {
		t.Errorf("no line %q in\n%q", want, script)
	}
}

// Serials compare as numbers of any length; a checkgroups without one is
// older than any with one (RFC 5537 §5.2.3).
func TestOlderSerial(t *testing.T) {
	for _, tc := range []struct {
		serial, than string
		want         bool
	}{
		{"4", "5", true},
		{"", "5", true},
		{"", "0", true},
		{"5", "5", false},
		{"005", "5", false},
		{"4", "005", true},
		{"6", "5", false},
		{"10", "9", false},
		{"9", "10", true},
		{"99999999999999999999", "100000000000000000000", true},
		{"100000000000000000000", "99999999999999999999", false},
		{"4", "", false},
		{"", "", false},
	} {
		if got := checkgroups.OlderSerial(tc.serial, tc.than); got != tc.want {
			t.Errorf("OlderSerial(%q, %q) = %v, want %v", tc.serial, tc.than, got, tc.want)
		}
	}
}

func TestScopeSelectedBy(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		patterns, scope string
		want            bool
	}{
		{"de.*", "de", true},
		{"de.*", "de.comp", true},
		{"de.*", "de comp", false},
		{"de.*", "det", false},
		{"comp.*,misc.*", "comp misc", true},
		{"de.comp.*", "de", false},
		{"de", "de", false},
		{"*", "de", true},
		{"de.*,!de.alt.*", "de", false},
		{"de.*,!de.alt.*", "de !de.alt", true},
		{"de.*,!de.alt.*", "de !de.alt.fan", false},
		{"de.*,!de.alt.fan", "de", false},
		{"de.*,!de.alt.fan", "de !de.alt", true},
		{"de.*,!de.alt.*", "de.comp", true},
		{"*,!de.*", "de", false},
		{"*,!de.*,de.comp.*", "de.comp", true},
		// Below the exclusion, something is selected again, but not all.
		{"de.*,!de.alt.*,de.alt.fan.*", "de", false},
		{"", "de", false},
	} {
		policy, err := groups.Compile(test.patterns)
		if err != nil {
			t.Fatal(err)
		}
		scope, err := checkgroups.ParseScope(test.scope)
		if err != nil {
			t.Fatal(err)
		}
		if got := scope.SelectedBy(policy); got != test.want {
			t.Errorf("scope %q by %q: %v", test.scope, test.patterns, got)
		}
	}
	all, _ := groups.Compile("*")
	if (checkgroups.Scope{}).SelectedBy(all) {
		t.Error("the zero scope is selected")
	}
}

// The choice names what is wanted or what is not, whichever is shorter, and never
// something that was not compared.
func TestChoose(t *testing.T) {
	t.Parallel()
	comparison := checkgroups.Comparison{Changes: []checkgroups.Change{
		{Command: checkgroups.Add, Name: "a.1"}, {Command: checkgroups.Add, Name: "a.2"}, {Command: checkgroups.Add, Name: "a.3"},
		{Command: checkgroups.Remove, Name: "r.1"}, {Command: checkgroups.Remove, Name: "r.2"},
		{Command: checkgroups.Moderate, Name: "m.1", Moderated: true}, {Command: checkgroups.Describe, Name: "m.1", Description: "x"},
	}}
	for _, test := range []struct{ choice, want string }{
		{`{"add":{"except":[]},"remove":{"only":[]},"moderate":{"except":[]},"describe":{"except":[]}}`,
			"add a.1|add a.2|add a.3|moderate m.1 true|describe m.1 x"},
		{`{"add":{"except":["a.2"]},"remove":{"only":["r.2"]},"moderate":{"only":["m.1"]},"describe":{"except":["m.1"]}}`,
			"add a.1|add a.3|remove r.2|moderate m.1 true"},
		{`{"add":{"only":[]},"remove":{"only":[]},"moderate":{"only":[]},"describe":{"only":[]}}`, ""},
		{`{"add":{"only":["r.1"]},"remove":{"only":[]},"moderate":{"only":[]},"describe":{"only":[]}}`, `error: the choice names "r.1", which is not among the groups to add`},
		{`{"add":{"only":[]},"remove":{"except":["r.3"]},"moderate":{"only":[]},"describe":{"only":[]}}`, `error: the choice names "r.3", which is not among the groups to remove`},
		{`{"add":{"only":["a.1","a.1"]},"remove":{"only":[]},"moderate":{"only":[]},"describe":{"only":[]}}`, `error: the choice names "a.1" twice among the groups to add`},
		{`{"add":{"only":[]},"remove":{"only":[]},"moderate":{"only":[]}}`, "error: the choice of groups to describe must say either which ones, or which ones not"},
		{`{"add":{"only":[],"except":[]},"remove":{"only":[]},"moderate":{"only":[]},"describe":{"only":[]}}`, "error: the choice of groups to add must say either which ones, or which ones not"},
	} {
		var choice checkgroups.Choice
		if err := json.Unmarshal([]byte(test.choice), &choice); err != nil {
			t.Fatal(err)
		}
		chosen, err := comparison.Choose(choice)
		var lines []string
		for _, change := range chosen {
			lines = append(lines, change.String())
		}
		got := strings.Join(lines, "|")
		if err != nil {
			got = "error: " + err.Error()
		}
		if got != test.want {
			t.Errorf("%s:\n%s; want\n%s", test.choice, got, test.want)
		}
	}
}
