// Package doctable reads the tables of the Markdown reference docs, so
// tests can check the docs against the code they describe.
//
// A table is a run of lines that start with "|": a header row, a
// separator row of dashes, and the body rows. Cells are split at "|"
// except where it is escaped as "\|", which reads as "|". Each cell is
// trimmed. Nothing else in the file is read.
package doctable

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

// Table is one table of a doc: its header cells, its body rows, and the
// heading it sits under.
type Table struct {
	Heading string
	Header  []string
	Rows    []Row
}

// Row is a body row of a table, with the line it is on.
type Row struct {
	Line  int
	Cells []string
}

// Column returns the index of the header cell name, or -1.
func (t Table) Column(name string) int {
	for i, cell := range t.Header {
		if cell == name {
			return i
		}
	}
	return -1
}

// Read returns the tables of the Markdown file at path, in order.
func Read(path string) ([]Table, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var tables []Table
	var heading string
	var current *Table
	fenced := false
	for i, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
		}
		if fenced {
			current = nil
			continue
		}
		if strings.HasPrefix(line, "#") {
			heading = strings.TrimSpace(strings.TrimLeft(line, "#"))
		}
		if !strings.HasPrefix(line, "|") {
			current = nil
			continue
		}
		cells := split(line)
		switch {
		case current == nil:
			tables = append(tables, Table{Heading: heading, Header: cells})
			current = &tables[len(tables)-1]
		case len(current.Rows) == 0 && separator(cells):
		default:
			if len(cells) != len(current.Header) {
				return nil, fmt.Errorf("%s:%d: %d cells, the header has %d", path, i+1, len(cells), len(current.Header))
			}
			current.Rows = append(current.Rows, Row{Line: i + 1, Cells: cells})
		}
	}
	return tables, nil
}

func split(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	var cells []string
	var cell strings.Builder
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\' && i+1 < len(line) && line[i+1] == '|':
			cell.WriteByte('|')
			i++
		case line[i] == '|':
			cells = append(cells, strings.TrimSpace(cell.String()))
			cell.Reset()
		default:
			cell.WriteByte(line[i])
		}
	}
	return append(cells, strings.TrimSpace(cell.String()))
}

func separator(cells []string) bool {
	for _, cell := range cells {
		if strings.Trim(cell, "-:") != "" {
			return false
		}
	}
	return true
}

var codeSpan = regexp.MustCompile("`([^`]*)`")

// Code returns the text of each code span in cell, in order.
func Code(cell string) []string {
	var spans []string
	for _, match := range codeSpan.FindAllStringSubmatch(cell, -1) {
		spans = append(spans, match[1])
	}
	return spans
}
