package nntp_test

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gonn/internal/doctable"
)

// The reference doc that TestTheReferenceDocDescribesEveryCapability checks
// against what sessions advertise.
const responsesDoc = "../../docs/reference/nntp-responses.md"

// What the test reads of nntp-responses.md, in tables only (see doctable):
//
//   - the table with the columns "Capability", "Transit mode", "Reader
//     mode" and "Meaning". The first code span of Capability is the
//     CAPABILITIES line, without the keywords for LIST. The mode columns
//     say when a session in that mode advertises it, in the words of
//     docStates. A session in transit mode after STARTTLS is not checked.
//   - the table with the columns "`LIST` keyword" and "Gives". The first
//     code span of the first column is the keyword.

// docStates are the session states that a cell of the mode columns stands
// for.
var docStates = map[string][]sessionState{
	"never":        nil,
	"always":       {plainState, encryptedState, loggedInState},
	"until login":  {plainState, encryptedState},
	"before TLS":   {plainState},
	"before login": {encryptedState},
	"after TLS":    {encryptedState, loggedInState},
	"after login":  {loggedInState},
}

// docDescriptions reads the rows of the doc's tables that have the columns
// key and description, by the first code span of key. Each needs a
// description.
func docDescriptions(t *testing.T, key, description string) (map[string]doctable.Row, doctable.Table) {
	t.Helper()
	tables, err := doctable.Read(responsesDoc)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		keyColumn, descriptionColumn := table.Column(key), table.Column(description)
		if keyColumn < 0 || descriptionColumn < 0 {
			continue
		}
		rows := map[string]doctable.Row{}
		for _, row := range table.Rows {
			where := responsesDoc + ":" + strconv.Itoa(row.Line)
			spans := doctable.Code(row.Cells[keyColumn])
			if len(spans) == 0 {
				t.Errorf("%s: no code span in the %s column", where, key)
				continue
			}
			if _, twice := rows[spans[0]]; twice {
				t.Errorf("%s: %s has a second row", where, spans[0])
			}
			if row.Cells[descriptionColumn] == "" {
				t.Errorf("%s: %s has no description", where, spans[0])
			}
			rows[spans[0]] = row
		}
		return rows, table
	}
	t.Fatalf("%s has no table with the columns %q and %q", responsesDoc, key, description)
	return nil, doctable.Table{}
}

// nntp-responses.md describes exactly the capabilities and LIST keywords
// that CAPABILITIES (RFC 3977 §5.2) gives, in each mode and session
// state. The list comes from the replies of running sessions.
func TestTheReferenceDocDescribesEveryCapability(t *testing.T) {
	capabilities, table := docDescriptions(t, "Capability", "Meaning")
	keywords, _ := docDescriptions(t, "`LIST` keyword", "Gives")
	for m, column := range map[mode]string{transitMode: "Transit mode", readerMode: "Reader mode"} {
		index := table.Column(column)
		if index < 0 {
			t.Fatalf("%s: the capability table has no %s column", responsesDoc, column)
		}
		for state, name := range sessionStates {
			t.Run(string(m)+" "+name, func(t *testing.T) {
				var advertised []string
				for _, line := range newTestSite(t, siteOptions{}).session(m, state).capabilities() {
					if label, arguments, _ := strings.Cut(line, " "); label == "LIST" {
						line = label
						got := strings.Fields(arguments)
						slices.Sort(got)
						if want := slices.Sorted(maps.Keys(keywords)); !slices.Equal(got, want) {
							t.Errorf("LIST advertises %q; %s describes %q", got, responsesDoc, want)
						}
					}
					advertised = append(advertised, line)
					if _, described := capabilities[line]; !described {
						t.Errorf("%s does not describe the capability %q", responsesDoc, line)
					}
				}
				for capability, row := range capabilities {
					states, known := docStates[row.Cells[index]]
					if !known {
						t.Errorf("%s:%d: the %s column says %q", responsesDoc, row.Line, column, row.Cells[index])
						continue
					}
					if got, want := slices.Contains(advertised, capability), slices.Contains(states, state); got != want {
						t.Errorf("%s:%d: %s is advertised: %v; the %s column says %q",
							responsesDoc, row.Line, capability, got, column, row.Cells[index])
					}
				}
			})
		}
	}
	if t.Failed() {
		t.Log("the comment above docStates in docs_test.go says what this test reads of the doc")
	}
}
