package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/doctable"
)

// adminDoc has the table of what the admin interface has of each command.
const adminDoc = "../../docs/handbook/20-admin-interface.md"

// TestTheHandbookSaysForEachCommandWhetherTheBrowserHasIt reads the table with the
// column "In the browser". Each runnable command stands in it once, and a command
// that the browser does not have comes with the reason.
func TestTheHandbookSaysForEachCommandWhetherTheBrowserHasIt(t *testing.T) {
	tables, err := doctable.Read(adminDoc)
	if err != nil {
		t.Fatal(err)
	}
	lines := map[string]int{}
	for _, table := range tables {
		if table.Header[0] != "Command" || !slices.Contains(table.Header, "In the browser") {
			continue
		}
		for _, row := range table.Rows {
			commands, page, why := doctable.Code(row.Cells[0]), row.Cells[1], row.Cells[2]
			if len(commands) == 0 {
				t.Errorf("line %d names no command", row.Line)
			}
			if page != "No" && !strings.HasPrefix(page, "**") {
				t.Errorf(`line %d: %q is neither "No" nor a page in bold`, row.Line, page)
			}
			if page == "No" && why == "" {
				t.Errorf("line %d does not say why the browser has no %s", row.Line, commands)
			}
			for _, command := range commands {
				if before, ok := lines[command]; ok {
					t.Errorf("%s stands on line %d and on line %d", command, before, row.Line)
				}
				lines[command] = row.Line
			}
		}
	}
	for _, command := range runnablePaths(command()) {
		if _, ok := lines[command.CommandPath()]; !ok {
			t.Errorf("%s does not say whether the browser has %s", adminDoc, command.CommandPath())
		}
		delete(lines, command.CommandPath())
	}
	for command, line := range lines {
		t.Errorf("line %d: there is no command %s", line, command)
	}
}
