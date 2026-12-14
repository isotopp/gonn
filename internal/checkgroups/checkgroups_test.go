package checkgroups_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gonn/internal/checkgroups"
	"gonn/internal/groups"
)

func body(lines ...string) []byte {
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func group(name string, moderated bool) groups.Group {
	return groups.Group{Name: name, Moderated: moderated}
}

// The body lists one group per line with a description; only the name and
// the " (Moderated)" suffix are used. Lines whose name breaks the group
// name rules, repeats an earlier line, or lies outside the scope are
// skipped and counted. Blank lines are not counted.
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
		group("comp.Upper", false), group("comp.bare", false), group("comp.lang.c", true), group("comp.lang.go", false),
		group("comp.mod", false), group("comp.os.linux", false), group("comp.std.c", true),
	}
	if !reflect.DeepEqual(message.Groups, want) {
		t.Errorf("groups = %v, want %v", message.Groups, want)
	}
	if message.Skipped != 6 {
		t.Errorf("skipped = %d, want 6", message.Skipped)
	}
	if message.Serial != 42 || message.Scope.String() != "comp" {
		t.Errorf("serial %d, scope %q", message.Serial, message.Scope)
	}
}

// Bare LF line ends are accepted, as is a last line without one.
func TestParseLineEnds(t *testing.T) {
	message, err := checkgroups.Parse("checkgroups", []byte("a.one\tx\na.two\tmod (Moderated)"), checkgroups.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []groups.Group{group("a.one", false), group("a.two", true)}; !reflect.DeepEqual(message.Groups, want) {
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
		serial  int64
		in, out []string
	}{
		{"checkgroups", body("comp.lang.go\tx", "news.admin\tx", "comp.os\tx"), "comp news", -1,
			[]string{"comp", "comp.lang.go", "news.groups"}, []string{"compx", "comps.lang", "alt.comp", "de.comp"}},
		{"Checkgroups de.comp", body("de.comp.lang.go\tx"), "de.comp", -1,
			[]string{"de.comp", "de.comp.os"}, []string{"de", "de.compx", "de.alt"}},
		{"checkgroups de !de.alt #7", body("de.comp\tx"), "!de.alt de", 7,
			[]string{"de", "de.comp", "de.alternative"}, []string{"de.alt", "de.alt.test", "alt"}},
		{"checkgroups  news\tcomp  comp  #0000000012", nil, "comp news", 12,
			[]string{"news.admin", "comp.x"}, []string{"misc"}},
		{"checkgroups #9999999999", body("a.b\tx"), "a", 9999999999, []string{"a.b"}, []string{"b"}},
	} {
		message, err := checkgroups.Parse(test.control, test.body, checkgroups.Limits{})
		if err != nil {
			t.Errorf("%q: %v", test.control, err)
			continue
		}
		if got := message.Scope.String(); got != test.scope || message.Serial != test.serial {
			t.Errorf("%q: scope %q serial %d, want %q %d", test.control, got, message.Serial, test.scope, test.serial)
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
		"checkgroups comp #12345678901",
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
// scope are never named.
func TestChanges(t *testing.T) {
	message, err := checkgroups.Parse("checkgroups de !de.alt", body(
		"de.comp.lang.go\tx", "de.comp.os\tx (Moderated)", "de.new\tx (Moderated)", "de.same\tx", "de.alt.ignored\tx"), checkgroups.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	carried, err := groups.NewCatalogue([]groups.Group{
		group("de.comp.lang.go", true), group("de.comp.os", true), group("de.same", false), group("de.gone", false),
		group("de", false), group("de.alt.kept", false), group("dex.kept", false), group("comp.kept", false),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []checkgroups.Change{
		{Command: "add", Name: "de.new", Moderated: true},
		{Command: "remove", Name: "de"},
		{Command: "remove", Name: "de.gone"},
		{Command: "moderate", Name: "de.comp.lang.go", Moderated: false},
	}
	if got := checkgroups.Changes(carried, message.Scope, message.Groups); !reflect.DeepEqual(got, want) {
		t.Fatalf("changes = %+v, want %+v", got, want)
	}
	if message.Skipped != 1 {
		t.Errorf("skipped = %d, want 1 (de.alt.ignored)", message.Skipped)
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
	if got := checkgroups.NewCarriedSet(carried).NewHierarchies(scope); !reflect.DeepEqual(got, []string{"de.alt", "news"}) {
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
		Site: site, Binary: filepath.Join(dir, "bin", "go'nn"), MessageID: id, Scope: scope, Serial: 42,
		Date: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), Sender: "Evil\n touch owned\r; $(touch owned)",
		Skipped: 3, New: []string{"comp"},
		Changes: []checkgroups.Change{
			{Command: "add", Name: "comp.new", Moderated: true}, {Command: "add", Name: "comp.plain"},
			{Command: "remove", Name: "comp.old"}, {Command: "moderate", Name: "comp.mod", Moderated: false},
		},
	})
	lines := strings.Split(script, "\n")
	if lines[0] != "set -eu" || lines[1] != `SITE=${GONN_SITE:-'`+strings.ReplaceAll(site, "'", `'\''`)+`'}` {
		t.Fatalf("script does not start with set -eu and SITE:\n%s", script)
	}
	for _, want := range []string{
		"# Scope: comp\n", "# Serial: 42\n", "# Message-ID: " + id + "\n", "# Skipped lines: 3",
		"# WARNING: this site carries no group in comp",
		"# Changes: 2 to add, 1 to remove, 1 to re-moderate\n",
		"\"$GONN\" operator group apply --site \"$SITE\" <<'EOF'\nadd comp.new moderated\nadd comp.plain\nremove comp.old\nmoderate comp.mod false\nEOF\n",
		"\"$GONN\" operator controlmsg ignore --site \"$SITE\" '<x'\\''`touch${IFS}owned`'\\''$(touch${IFS}owned)@example.net>'\n",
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
		"if [ \"$2\" = group ]; then cat >>\"$RECORD\"; fi\n"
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
	want := "[operator][group][apply][--site][" + site + "]\n" +
		"add comp.new moderated\nadd comp.plain\nremove comp.old\nmoderate comp.mod false\n" +
		"[operator][controlmsg][ignore][--site][" + site + "][" + id + "]\n"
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
		Site: "/site", Binary: "/bin/gonn", MessageID: "<a@b>", Scope: scope, Serial: -1, Sender: "x@example.net",
	})
	for _, want := range []string{"# Scope: comp news\n", "# Serial: none\n", "# Skipped lines: 0",
		"# Changes: 0 to add, 0 to remove, 0 to re-moderate\n", "<<'EOF'\nEOF\n"} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %q:\n%s", want, script)
		}
	}
	if strings.Contains(script, "WARNING") {
		t.Errorf("script warns without a new hierarchy:\n%s", script)
	}
}
