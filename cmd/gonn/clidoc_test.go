package main

import (
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"gonn/internal/doctable"
	"gonn/internal/site"
)

// cliDoc is the command reference that TestCLIDocMatchesTheCommandTree
// checks against the command tree.
const cliDoc = "../../docs/reference/cli.md"

// What TestCLIDocMatchesTheCommandTree reads of cli.md: only the tables
// with these first header cells, and in them only the first code span of
// the first cell (doctable reads "\|" as "|"). Other tables, the second
// cell and the prose are not read.
//
//   - "Command": the code span is a usage line, such as
//     "gonn init [--tls-cert <file> --tls-key <file>]" or
//     "group add <name> [--moderated]". A leading "gonn" is optional. The
//     command path is the words up to the first one that is not a
//     lowercase name (an argument, a bracket or a flag). Every --name in
//     the span is a flag of that command; "--<key>" stands for one flag
//     per setting of the settings table, which serve has. A command may
//     have several rows, such as storage buffer remove with --yes and with
//     --automatic; its flags are those of all its rows.
//   - "Flag": the global flags, such as "--site <dir>". Each is a
//     persistent flag of gonn, which every command takes.
//   - "Old path": the deprecated paths, such as "operator group …". The
//     first code span of the second cell is the new path. A trailing "…"
//     means every command under the path.
//
// Every visible runnable command has a row, and its rows name exactly its
// own flags plus any global ones; --output is named on the rows of the
// commands that print JSON and nowhere else. Every command under a hidden
// one sits under an old path; each old path is hidden and each new path
// visible. A row naming anything else fails.
const (
	commandColumn = "Command"
	flagColumn    = "Flag"
	oldPathColumn = "Old path"
)

var (
	docFlag     = regexp.MustCompile(`--[a-z][a-z0-9.-]*`)
	commandWord = regexp.MustCompile(`^[a-z][a-z-]*$`)
)

// cliDocument is what cli.md says about the command tree.
type cliDocument struct {
	// commands maps each command path, such as "gonn group add", to the
	// flags its rows name and the line of its first row.
	commands map[string]docCommand
	// global lists the global flags.
	global []string
	// deprecated maps each old path, such as "gonn operator group", to its
	// new path.
	deprecated map[string]string
	lines      map[string]int
}

type docCommand struct {
	line  int
	flags []string
}

func readCLIDoc(t *testing.T) cliDocument {
	t.Helper()
	tables, err := doctable.Read(cliDoc)
	if err != nil {
		t.Fatal(err)
	}
	doc := cliDocument{commands: map[string]docCommand{}, deprecated: map[string]string{}, lines: map[string]int{}}
	for _, table := range tables {
		for _, row := range table.Rows {
			spans := doctable.Code(row.Cells[0])
			if len(spans) == 0 {
				continue
			}
			usage := strings.Fields(spans[0])
			if len(usage) > 0 && usage[0] == "gonn" {
				usage = usage[1:]
			}
			switch table.Header[0] {
			case commandColumn:
				path := "gonn"
				for _, word := range usage {
					if !commandWord.MatchString(word) {
						break
					}
					path += " " + word
				}
				command := doc.commands[path]
				if command.line == 0 {
					command.line = row.Line
				}
				if strings.Contains(spans[0], "--<key>") {
					for _, setting := range site.Settings() {
						command.flags = append(command.flags, setting.Flag())
					}
				}
				command.flags = append(command.flags, docFlag.FindAllString(spans[0], -1)...)
				doc.commands[path] = command
			case flagColumn:
				doc.global = append(doc.global, docFlag.FindAllString(spans[0], -1)...)
			case oldPathColumn:
				newSpans := doctable.Code(row.Cells[1])
				if len(newSpans) == 0 {
					t.Errorf("%s:%d: the deprecated path %s has no new path", cliDoc, row.Line, spans[0])
					continue
				}
				old := "gonn " + strings.TrimSpace(strings.TrimSuffix(spans[0], "…"))
				doc.deprecated[old] = "gonn " + strings.TrimSpace(strings.TrimSuffix(newSpans[0], "…"))
				doc.lines[old] = row.Line
			}
		}
	}
	return doc
}

// localFlags returns the flags cmd has itself, as --name, sorted, without
// --help.
func localFlags(cmd *cobra.Command) []string {
	var flags []string
	cmd.LocalNonPersistentFlags().VisitAll(func(flag *pflag.Flag) {
		if flag.Name != "help" {
			flags = append(flags, "--"+flag.Name)
		}
	})
	sort.Strings(flags)
	return flags
}

// findCommand returns the command at path, such as "gonn group add", or
// nil.
func findCommand(root *cobra.Command, path string) *cobra.Command {
	cmd, rest, err := root.Find(strings.Fields(path)[1:])
	if err != nil || len(rest) > 0 || cmd.CommandPath() != path {
		return nil
	}
	return cmd
}

func underHidden(cmd *cobra.Command) bool {
	for ; cmd != nil; cmd = cmd.Parent() {
		if cmd.Hidden {
			return true
		}
	}
	return false
}

// cli.md names every visible runnable command and each of its flags, the
// global flags, and every deprecated path, and nothing that does not
// exist.
func TestCLIDocMatchesTheCommandTree(t *testing.T) {
	t.Parallel()
	doc := readCLIDoc(t)
	root := command()

	visible := runnablePaths(root, false)
	for _, cmd := range visible {
		documented, ok := doc.commands[cmd.CommandPath()]
		if !ok {
			t.Errorf("%s: %s is missing from a Command table", cliDoc, cmd.CommandPath())
			continue
		}
		got := slices.Compact(slices.Sorted(slices.Values(documented.flags)))
		var named []string
		for _, flag := range got {
			if !slices.Contains(doc.global, flag) {
				named = append(named, flag)
			}
		}
		if want := localFlags(cmd); !slices.Equal(named, want) {
			t.Errorf("%s:%d: %s names the flags %q; the command has %q", cliDoc, documented.line, cmd.CommandPath(), named, want)
		}
		// --output json is named on the rows of the commands that print
		// JSON, and only there.
		json, mentioned := cmd.Annotations[jsonOutputAnnotation] != "", slices.Contains(got, "--"+outputFlag)
		if json != mentioned {
			t.Errorf("%s:%d: %s prints JSON: %v; its rows name --output: %v", cliDoc, documented.line, cmd.CommandPath(), json, mentioned)
		}
	}
	for path, documented := range doc.commands {
		cmd := findCommand(root, path)
		if cmd == nil || !cmd.Runnable() || underHidden(cmd) {
			t.Errorf("%s:%d: %s is not a visible command", cliDoc, documented.line, path)
		}
	}

	var global []string
	root.PersistentFlags().VisitAll(func(flag *pflag.Flag) { global = append(global, "--"+flag.Name) })
	sort.Strings(global)
	if got := slices.Sorted(slices.Values(doc.global)); !slices.Equal(got, global) {
		t.Errorf("%s: the Flag table names %q; gonn's global flags are %q", cliDoc, got, global)
	}

	// Every command under a hidden one sits under a deprecated path of
	// the table, and each old path is hidden and its new path visible.
	for _, cmd := range runnablePaths(root, true) {
		covered := false
		for old := range doc.deprecated {
			if path := cmd.CommandPath(); path == old || strings.HasPrefix(path, old+" ") {
				covered = true
			}
		}
		if !covered {
			t.Errorf("%s: the deprecated %s is missing from the Old path table", cliDoc, cmd.CommandPath())
		}
	}
	for old, moved := range doc.deprecated {
		line := doc.lines[old]
		if cmd := findCommand(root, old); cmd == nil || !underHidden(cmd) {
			t.Errorf("%s:%d: %s is not a deprecated path", cliDoc, line, old)
		}
		if cmd := findCommand(root, moved); cmd == nil || underHidden(cmd) {
			t.Errorf("%s:%d: the new path %s of %s is not a visible command", cliDoc, line, moved, old)
		}
	}
	if t.Failed() {
		t.Log("the comment above commandColumn in clidoc_test.go says what this test reads of cli.md")
	}
}
