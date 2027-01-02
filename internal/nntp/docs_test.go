package nntp_test

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/docsource"
	"github.com/isotopp/gonn/internal/doctable"
)

// The reference doc that the tests here check against what sessions advertise
// and against the replies in the source.
const responsesDoc = "../../docs/reference/nntp-responses.md"

// What the tests read of nntp-responses.md, in tables only (see doctable):
//
//   - the table with the columns "Capability", "Transit mode", "Reader
//     mode" and "Meaning". The first code span of Capability is the
//     CAPABILITIES line, without the keywords for LIST. The mode columns
//     say when a session in that mode advertises it, in the words of
//     docStates. A session in transit mode after STARTTLS is not checked.
//   - the table with the columns "`LIST` keyword" and "Gives". The first
//     code span of the first column is the keyword.
//   - the tables with the columns "Code", "Text" and "When". The code spans of
//     Code are the codes, those of Text the texts, with <placeholders>. With
//     several codes, each has the text at its place; with one, it has them all.
//     Which mode sends a reply is not checked. The source has "501 … takes no
//     arguments" and "503 … not permitted on …" with the command as it comes, so
//     these match the name of any command.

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

// nntp-responses.md has exactly the replies that the source of this package can
// send.
func TestTheReferenceDocHasEveryReply(t *testing.T) {
	source, _, err := docsource.Load(false, "github.com/isotopp/gonn/internal/nntp")
	if err != nil {
		t.Fatal(err)
	}
	replies, err := source.Replies(
		// These read or write out the fields of a reply.
		"newReply", "(nntpReply).write", "(*refusalLog).refused",
		// These write to a connection.
		"(*nntpSession).send", "(*nntpSession).block", "(*nntpSession).pipeline", "(*Service).refuse",
		// This writes nothing.
		"(*nntpSession).lingeringClose",
		// These only hand it on.
		"(*Service).accept", "(*Service).admit", "(*Service).serveSession", "(*nntpSession).secure")
	if err != nil {
		t.Fatal(err)
	}
	tables, err := doctable.Read(responsesDoc)
	if err != nil {
		t.Fatal(err)
	}
	described := make([]bool, len(replies))
	for _, table := range tables {
		code, text, when := table.Column("Code"), table.Column("Text"), table.Column("When")
		if code < 0 || text < 0 || when < 0 {
			continue
		}
		for _, row := range table.Rows {
			where := responsesDoc + ":" + strconv.Itoa(row.Line)
			codes, texts := doctable.Code(row.Cells[code]), doctable.Code(row.Cells[text])
			if len(texts) == 0 || len(codes) != 1 && len(codes) != len(texts) {
				t.Errorf("%s: %d codes and %d texts", where, len(codes), len(texts))
				continue
			}
			if row.Cells[when] == "" {
				t.Errorf("%s: %s has no description", where, row.Cells[text])
			}
			for i, text := range texts {
				code := codes[0]
				if len(codes) > 1 {
					code = codes[i]
				}
				sent := false
				for n, reply := range replies {
					if reply.Code == code && replyText(reply.Text).MatchString(text) {
						described[n], sent = true, true
					}
				}
				if !sent {
					t.Errorf("%s: gonn does not send %s %q", where, code, text)
				}
			}
		}
	}
	for n, reply := range replies {
		if !described[n] {
			t.Errorf("%s lacks the reply %s %q (%s)", responsesDoc, reply.Code, reply.Text, strings.Join(reply.Places, ", "))
		}
	}
	if t.Failed() {
		t.Log("the comment above docStates in docs_test.go says what this test reads of the doc")
	}
}

// replyText returns a pattern for how the page writes the text of a reply. If all
// of the text comes at run time, the page has only placeholders.
func replyText(text string) *regexp.Regexp {
	run := ".+"
	if strings.Trim(text, docsource.Unknown+" ") == "" {
		run = "<[^>]+>"
	}
	return regexp.MustCompile("^" + strings.ReplaceAll(regexp.QuoteMeta(text), docsource.Unknown, run) + "$")
}
