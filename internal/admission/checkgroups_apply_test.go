package admission_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/checkgroups"
	"github.com/isotopp/gonn/internal/control"
)

func (s *reviewSite) compare(id string) admission.CheckgroupsComparison {
	s.t.Helper()
	comparison, err := s.service.CompareCheckgroups(s.t.Context(), []string{id})
	if err != nil {
		s.t.Fatal(err)
	}
	return comparison
}

// chosen are the arguments for a choice, as the page sends them. choice changes the usual
// one: all but the removals.
func chosen(comparison admission.CheckgroupsComparison, change func(*checkgroups.Choice)) []string {
	all, none := checkgroups.Part{Except: []string{}}, checkgroups.Part{Only: []string{}}
	choice := checkgroups.Choice{Add: all, Remove: none, Moderate: all, Describe: all}
	if change != nil {
		change(&choice)
	}
	args, sum := []string{comparison.Message.MessageID}, 0
	for _, part := range []struct {
		checkgroups.Part
		of int
	}{{choice.Add, len(comparison.Add)}, {choice.Remove, len(comparison.Remove)}, {choice.Moderate, len(comparison.Moderate)}, {choice.Describe, len(comparison.Describe)}} {
		count := len(part.Only)
		if part.Except != nil {
			count = part.of - len(part.Except)
		}
		args, sum = append(args, strconv.Itoa(count)), sum+part.of-count
	}
	text, err := json.Marshal(choice)
	if err != nil {
		panic(err)
	}
	return append(args, strconv.Itoa(sum), comparison.Mark, string(text))
}

func everything(choice *checkgroups.Choice) { choice.Remove = checkgroups.Part{Except: []string{}} }

func nothing(choice *checkgroups.Choice) {
	none := checkgroups.Part{Only: []string{}}
	*choice = checkgroups.Choice{Add: none, Remove: none, Moderate: none, Describe: none}
}

func (s *reviewSite) apply(args []string) string {
	s.t.Helper()
	out, err := s.service.ApplyCheckgroups(s.t.Context(), args)
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

// refused checks that applying fails with these words, and that nothing has changed.
func (s *reviewSite) refused(args []string, words string) {
	s.t.Helper()
	file, list, creations := s.groupFile(), s.list(), s.creations()
	if out, err := s.service.ApplyCheckgroups(s.t.Context(), args); err == nil || !strings.Contains(err.Error(), words) {
		s.t.Errorf("applying gives %q, %v; want %q", out, err, words)
	}
	if s.groupFile() != file || s.list() != list || !reflect.DeepEqual(s.creations(), creations) {
		s.t.Fatalf("a refused choice changed something:\n%s\n%s", s.groupFile(), s.list())
	}
}

func TestCompareCheckgroups(t *testing.T) {
	s := differingSite(t)
	before := s.groupFile()
	got := s.compare("<cg@example.net>")
	want := admission.Differences{
		Add: []admission.ListedGroup{{Name: "comp.hash", Moderated: true, Submission: "wrapped"}, {Name: "comp.new", Description: "moderated by nobody, $(touch owned) 'quoted'"},
			{Name: "de.leer"}, {Name: "de.neu", Moderated: true, Submission: "wrapped", Description: "Straße"}},
		Remove:   []admission.ListedGroup{{Name: "comp.old", Moderated: true, Submission: "wrapped", Description: "Gone <b>soon</b>"}, {Name: "comp.older"}},
		Moderate: []admission.ListedGroup{{Name: "comp.lang.c", Moderated: true, Submission: "plain", Description: "The C language"}, {Name: "comp.lang.go", Description: "Go"}},
		Describe: []admission.DescriptionDifference{{Name: "comp.lang.c", Before: "The C language", After: "C, no longer moderated"}, {Name: "comp.lang.go", Before: "Go", After: "Go, reviewed"}},
		LeftOut:  []string{"comp.hash", "comp.latin"},
	}
	if !reflect.DeepEqual(got.Differences, want) {
		t.Errorf("the differences are\n%+v\nwant\n%+v", got.Differences, want)
	}
	if got.Listed != 9 || got.Skipped != 2 || !reflect.DeepEqual(got.Message.NewHierarchies, []string{"de"}) || got.Message.Signature.State != "not checked" {
		t.Errorf("the comparison is %+v", got)
	}
	if s.groupFile() != before || s.compare("<cg@example.net>").Mark != got.Mark {
		t.Error("comparing changed something")
	}
	s.accept("<ng@example.net>", "newgroup comp.other")
	for id, words := range map[string]string{"<none@example.net>": "no longer waits", "<ng@example.net>": "not a checkgroups"} {
		if _, err := s.service.CompareCheckgroups(t.Context(), []string{id}); err == nil || !strings.Contains(err.Error(), words) {
			t.Errorf("comparing %s: %v", id, err)
		}
	}
}

// Two sites get the same message. One runs the commands of the script, and the other
// applies the same changes with the action.
func TestTheActionDoesWhatTheScriptDoes(t *testing.T) {
	for name, test := range map[string]struct {
		change func(*checkgroups.Choice)
		drop   []string // The lines that the operator takes out of the script.
	}{
		"all":         {everything, nil},
		"no removals": {nil, []string{"remove comp.old\n", "remove comp.older\n"}},
		"a part": {func(c *checkgroups.Choice) {
			c.Add.Except = []string{"de.leer"}
			c.Remove = checkgroups.Part{Only: []string{"comp.old"}}
			c.Describe = checkgroups.Part{Only: []string{"comp.lang.go"}}
		}, []string{"add de.leer\n", "remove comp.older\n", "describe comp.lang.c C, no longer moderated\n"}},
		"nothing": {nothing, nil},
	} {
		t.Run(name, func(t *testing.T) {
			scripted, applied := differingSite(t), differingSite(t)
			_, lines, _ := strings.Cut(scripted.script("<cg@example.net>"), "<<'EOF'\n")
			lines, _, _ = strings.Cut(lines, "EOF\n")
			if name == "nothing" {
				lines = ""
			}
			for _, line := range test.drop {
				if !strings.Contains(lines, line) {
					t.Fatalf("the script has no line %q", line)
				}
				lines = strings.Replace(lines, line, "", 1)
			}
			if _, err := scripted.service.ApplyGroups([]string{lines}); err != nil {
				t.Fatal(err)
			}
			scripted.review("<cg@example.net>", true)

			out := applied.apply(chosen(applied.compare("<cg@example.net>"), test.change))
			if want := fmt.Sprintf("applied %d changes: ", strings.Count(lines, "\n")); !strings.HasPrefix(out, want) {
				t.Errorf("applying says %q, want %q", out, want)
			}
			if got, want := applied.groupFile(), scripted.groupFile(); got != want {
				t.Errorf("the groups are\n%s\nwith the script\n%s", got, want)
			}
			if got, want := applied.list(), scripted.list(); got != want || !strings.Contains(got, "applied checkgroups !comp.sys comp de #42\n") {
				t.Errorf("the list is\n%s\nwith the script\n%s", got, want)
			}
			if got, want := applied.creations(), scripted.creations(); !reflect.DeepEqual(got, want) {
				t.Errorf("the creations are\n%v\nwith the script\n%v", got, want)
			}
		})
	}
}

// Whatever differs from what the page showed is refused, also if it is not among what was
// chosen. Groups outside the scope do not matter.
func TestOnlyWhatWasComparedIsApplied(t *testing.T) {
	const id = "<cg@example.net>"
	for name, change := range map[string]func(s *reviewSite) (string, error){
		"a listed group is added": func(s *reviewSite) (string, error) { return s.service.SetGroup([]string{"de.neu", "false"}, true) },
		"another group is added":  func(s *reviewSite) (string, error) { return s.service.SetGroup([]string{"comp.extra", "false"}, true) },
		"one that was to go is gone": func(s *reviewSite) (string, error) {
			return s.service.RemoveGroup([]string{"comp.older"})
		},
		"one that was to go has a new description": func(s *reviewSite) (string, error) {
			return s.service.DescribeGroup([]string{"comp.older", "It is used"})
		},
		"a description that was to be replaced": func(s *reviewSite) (string, error) {
			return s.service.DescribeGroup([]string{"comp.lang.c", "Mine"})
		},
		"the mail of a moderated group": func(s *reviewSite) (string, error) {
			return s.service.SetGroup([]string{"comp.lang.c", "true", "wrapped"}, false)
		},
		"a group that was right": func(s *reviewSite) (string, error) {
			return s.service.SetGroup([]string{"comp.lang.same", "false"}, false)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := differingSite(t)
			args := chosen(s.compare(id), nothing)
			if out, err := change(s); err != nil {
				t.Fatalf("%q, %v", out, err)
			}
			s.refused(args, "has changed since the page showed it; nothing was changed")
			s.apply(chosen(s.compare(id), nil))
		})
	}
	s := differingSite(t)
	args := chosen(s.compare(id), nil)
	s.carry("misc.new")
	s.carry("comp.sys.new")
	s.carry("de")
	if _, err := s.service.RemoveGroup([]string{"misc.kept"}); err != nil {
		t.Fatal(err)
	}
	s.refused(args, "has changed") // By the group de, which is in the scope.
	if _, err := s.service.RemoveGroup([]string{"de"}); err != nil {
		t.Fatal(err)
	}
	s.apply(args)
	if file := s.groupFile(); !strings.Contains(file, "misc.new") || strings.Contains(file, "misc.kept") || !strings.Contains(file, "comp.sys.new") {
		t.Errorf("the groups outside the scope are\n%s", file)
	}
}

func TestAMessageThatNoLongerWaitsIsNotApplied(t *testing.T) {
	const id = "<cg@example.net>"
	for name, change := range map[string]func(s *reviewSite){
		"ignored": func(s *reviewSite) { s.review(id, false) },
		"applied": func(s *reviewSite) { s.review(id, true) },
		"replaced": func(s *reviewSite) {
			s.acceptCheckgroups("<newer@example.net>", "checkgroups comp de !comp.sys #43", time.Unix(1740000001, 0), "comp.lang.c\tC\r\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := differingSite(t)
			args := chosen(s.compare(id), everything)
			change(s)
			s.refused(args, "no longer waits: somebody decided on it, or a newer one took its place; nothing was changed")
		})
	}
}

// What a page would never send is refused, too.
func TestAWrongChoiceIsRefused(t *testing.T) {
	s := differingSite(t)
	comparison := s.compare("<cg@example.net>")
	with := func(at int, value string) []string {
		args := chosen(comparison, nil)
		args[at] = value
		return args
	}
	s.refused(chosen(comparison, nil)[:7], "expected")
	s.refused(with(1, "3"), "the numbers are not those of the choice")
	s.refused(with(5, "1"), "the numbers are not those of the choice")
	s.refused(with(6, ""), "has changed since")
	s.refused(with(7, "{"), "the choice is not valid")
	s.refused(with(7, `{"added":{}}`), "the choice is not valid")
	s.refused(with(7, "{}"), "must say")
	s.refused(chosen(comparison, func(c *checkgroups.Choice) { c.Remove = checkgroups.Part{Only: []string{"misc.kept"}} }), `names "misc.kept", which is not among the groups to remove`)
	// The way through JSON keeps the difference between none and all.
	if text, err := json.Marshal(checkgroups.Part{Only: []string{}}); err != nil || string(text) != `{"only":[]}` {
		t.Errorf("no group is %s, %v", text, err)
	}
}

// If groups.yaml cannot be written, or has edits that are not loaded, neither the groups
// nor the serial change, and the message still waits.
func TestAFailedSaveAppliesNothing(t *testing.T) {
	s := differingSite(t)
	args := chosen(s.compare("<cg@example.net>"), everything)
	loaded, groups := s.groupFile(), s.service.Groups()
	s.writeGroupFile(loaded + "  - name: comp.edited\n")
	s.refused(args, notLoaded)
	s.writeGroupFile(loaded)

	if os.Getuid() == 0 {
		t.Skip("root writes everywhere")
	}
	if err := os.Chmod(s.dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(s.dir, 0o700) })
	s.refused(args, "permission denied")
	if !s.service.Groups().Equal(groups) {
		t.Error("the catalogue in use has changed")
	}
	if err := os.Chmod(s.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	s.apply(args)
	if got := s.list(); got != "pending: 0 of at most 100\napplied checkgroups !comp.sys comp de #42\n" {
		t.Errorf("the list is %q", got)
	}
}

// gonn can stop after it has written groups.yaml and before it has recorded the message,
// or that write can fail. Then the message waits with what was left out, the old page is
// refused, and a second try records it.
func TestAMessageThatCouldNotBeRecordedIsAppliedAgain(t *testing.T) {
	logged := captureLog(t)
	const id = "<cg@example.net>"
	s := differingSite(t)
	args := chosen(s.compare(id), nil)
	s.inDatabase("CREATE TRIGGER refuse BEFORE INSERT ON applied_checkgroups BEGIN SELECT RAISE(ABORT, 'refused'); END")
	_, err := s.service.ApplyCheckgroups(t.Context(), args)
	refusal, ok := errors.AsType[*control.Refusal](err)
	if !ok || !strings.HasPrefix(refusal.Words, "8 changes to the groups were made, but the message could not be recorded as applied, so it still waits") || refusal.Cause == nil {
		t.Fatalf("a message that is not recorded: %v", err)
	}
	if logged.count("record a checkgroups as applied") != 1 {
		t.Errorf("the log is\n%s", logged.data.String())
	}
	s.inDatabase("DROP TRIGGER refuse")
	s.start(100) // As after a crash.
	file := s.groupFile()
	if !strings.Contains(file, "comp.new") || !strings.Contains(s.list(), id) || strings.Contains(s.list(), "applied checkgroups") {
		t.Fatalf("the groups are\n%s\nand the list\n%s", file, s.list())
	}
	s.refused(args, "has changed since")
	left := s.compare(id)
	if len(left.Add)+len(left.Moderate)+len(left.Describe) != 0 || len(left.Remove) != 2 {
		t.Errorf("left are %+v", left.Differences)
	}
	s.apply(chosen(left, nil))
	if s.groupFile() != file || s.list() != "pending: 0 of at most 100\napplied checkgroups !comp.sys comp de #42\n" {
		t.Errorf("after the second try, the groups are\n%s\nand the list\n%s", s.groupFile(), s.list())
	}
}

// The journal gets the chosen groups, removed ones first, and nothing if the change was
// refused.
func TestApplyingNamesTheChosenGroups(t *testing.T) {
	const id = "<cg@example.net>"
	s := differingSite(t)
	comparison := s.compare(id)
	args := chosen(comparison, everything)
	ctx, named := control.CollectThings(t.Context())
	if _, err := s.service.ApplyCheckgroups(ctx, append(slices.Clone(args[:6]), "another mark", args[7])); err == nil || len(*named) != 0 {
		t.Fatalf("a refused change: %v, about %q", err, *named)
	}
	if _, err := s.service.ApplyCheckgroups(ctx, args); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for i, group := range comparison.Remove {
		if i >= len(*named) || (*named)[i] != group.Name {
			t.Fatalf("the journal names %q; want the removed groups first", *named)
		}
		want[group.Name] = true
	}
	for _, group := range slices.Concat(comparison.Add, comparison.Moderate) {
		want[group.Name] = true
	}
	for _, group := range comparison.Describe {
		want[group.Name] = true
	}
	if got := slices.Sorted(slices.Values(*named)); !slices.Equal(got, slices.Sorted(maps.Keys(want))) {
		t.Errorf("the journal names %q; want %v", got, want)
	}
}

// The journal has room for few names, so the log has every group that a batch or a
// checkgroups removed, in lines that journald does not split.
func TestTheLogHasEveryRemovedGroup(t *testing.T) {
	logged := captureLog(t)
	s := newReviewSite(t, 100)
	var add, remove strings.Builder
	for i := range 1000 {
		fmt.Fprintf(&add, "add local.group-with-a-long-name.%04d\n", i)
		fmt.Fprintf(&remove, "remove local.group-with-a-long-name.%04d\n", i)
	}
	for _, batch := range []string{add.String(), remove.String()} {
		if _, err := s.service.ApplyGroups([]string{batch}); err != nil {
			t.Fatal(err)
		}
	}
	seen := 0
	for line := range strings.Lines(logged.data.String()) {
		if !strings.Contains(line, "groups removed") {
			continue
		}
		if len(line) > 10<<10 || !strings.Contains(line, " of=1000") {
			t.Errorf("a line of %d bytes: %.100s", len(line), line)
		}
		seen += strings.Count(line, "local.group-with-a-long-name.")
	}
	if seen != 1000 {
		t.Errorf("the log has %d of 1000 removed groups", seen)
	}
}
