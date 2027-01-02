package main

import (
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/isotopp/gonn/internal/doctable"
	"github.com/isotopp/gonn/internal/site"
)

// cliDoc is the command reference that TestCLIDocMatchesTheCommandTree
// checks against the command tree.
const cliDoc = "../../docs/reference/cli.md"

// jsonDoc has the fields of each command's JSON output.
const jsonDoc = "../../docs/reference/json-output.md"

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
//
// Every runnable command has a row, and its rows name exactly its own flags
// plus any global ones; --output is named on the rows of the commands that
// print JSON and nowhere else. A row naming anything else fails.
const (
	commandColumn = "Command"
	flagColumn    = "Flag"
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
	doc := cliDocument{commands: map[string]docCommand{}}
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

// cli.md names every runnable command and each of its flags, and the global
// flags, and nothing that does not exist.
func TestCLIDocMatchesTheCommandTree(t *testing.T) {
	t.Parallel()
	doc := readCLIDoc(t)
	root := command()

	for _, cmd := range runnablePaths(root) {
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
		if cmd == nil || !cmd.Runnable() {
			t.Errorf("%s:%d: %s is not a command", cliDoc, documented.line, path)
		}
	}

	var global []string
	root.PersistentFlags().VisitAll(func(flag *pflag.Flag) { global = append(global, "--"+flag.Name) })
	sort.Strings(global)
	if got := slices.Sorted(slices.Values(doc.global)); !slices.Equal(got, global) {
		t.Errorf("%s: the Flag table names %q; gonn's global flags are %q", cliDoc, got, global)
	}
	if t.Failed() {
		t.Log("the comment above commandColumn in clidoc_test.go says what this test reads of cli.md")
	}
}

// json-output.md has a section for each command that prints JSON, headed by the
// command in a code span, and for no other.
func TestTheJSONDocHasEveryCommandThatPrintsJSON(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile(jsonDoc)
	if err != nil {
		t.Fatal(err)
	}
	var documented []string
	for _, heading := range regexp.MustCompile("(?m)^## `(gonn [^`]*)`$").FindAllStringSubmatch(string(page), -1) {
		documented = append(documented, heading[1])
	}
	slices.Sort(documented)

	var printing []string
	for _, cmd := range runnablePaths(command()) {
		if cmd.Annotations[jsonOutputAnnotation] != "" {
			printing = append(printing, cmd.CommandPath())
		}
	}
	slices.Sort(printing)
	if !slices.Equal(documented, printing) {
		t.Errorf("%s has sections for %q; the commands that print JSON are %q", jsonDoc, documented, printing)
	}
}
