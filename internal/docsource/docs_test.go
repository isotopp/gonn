package docsource

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/isotopp/gonn/internal/doctable"
)

const (
	docs    = "../../docs"
	logsDoc = docs + "/reference/log-messages.md"
)

// What the tests read of log-messages.md, in tables only (see doctable): those
// with the columns "Message", "Level", "Fields" and "Meaning, and what to do". The
// code span of Message is the text, with Unknown for what is known only at run
// time; the code spans of Level and Fields are all levels and fields that some
// call gives the message.

// listed has the calls that cannot keep the rule of Source.Messages. Nothing checks
// what it says of them, so it has to change with them.
var listed = map[string]Message{
	"runtime settings": {Fields: []string{Unknown}}, // One for each setting.
	"settings sources": {Fields: []string{Unknown}},
	`"article store: " + fmt.Sprintf(format, args...)`: {Text: "article store: " + Unknown},
	"admission state changed": {
		Levels: []string{"INFO", "WARN", "ERROR"},
		Fields: []string{"state", "reason", "from", "store", "error"},
	},
	"genuine group control message applied":                         {Fields: appliedFields},
	"genuine group control message applied, it removed many groups": {Fields: appliedFields},
}

var appliedFields = []string{"command", "group", "scope", "changes", "added", "changed", "removed", "no-longer-pending", "message-id", "key"}

// source is the source of the gonn command, which takes a second to read.
var source = sync.OnceValues(func() ([]Message, error) {
	s, leftOut, err := Load(true, "github.com/isotopp/gonn/cmd/gonn")
	if err != nil {
		return nil, err
	}
	omitted = leftOut
	return s.Messages(listed)
})

// omitted has the files that source has not read.
var omitted []string

func messages(t *testing.T) []Message {
	t.Helper()
	found, err := source()
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// log-messages.md has exactly the messages of the code, with their levels and
// fields.
func TestTheReferenceDocHasEveryLogMessage(t *testing.T) {
	inCode := map[string]Message{}
	for _, message := range messages(t) {
		inCode[message.Text] = message
	}
	tables, err := doctable.Read(logsDoc)
	if err != nil {
		t.Fatal(err)
	}
	onPage := map[string]bool{}
	for _, table := range tables {
		text, level, fields, meaning := table.Column("Message"), table.Column("Level"), table.Column("Fields"), table.Column("Meaning, and what to do")
		if text < 0 {
			continue
		}
		if level < 0 || fields < 0 || meaning < 0 {
			t.Errorf("%s: the table under %q lacks a column", logsDoc, table.Heading)
			continue
		}
		for _, row := range table.Rows {
			where := logsDoc + ":" + strconv.Itoa(row.Line)
			spans := doctable.Code(row.Cells[text])
			if len(spans) != 1 {
				t.Errorf("%s: want one code span in the Message column", where)
				continue
			}
			if onPage[spans[0]] {
				t.Errorf("%s: %q has a second row", where, spans[0])
			}
			onPage[spans[0]] = true
			if row.Cells[meaning] == "" {
				t.Errorf("%s: %q has no meaning", where, spans[0])
			}
			message, ok := inCode[spans[0]]
			if !ok {
				t.Errorf("%s: gonn does not log %q", where, spans[0])
				continue
			}
			same(t, where, spans[0], "levels", doctable.Code(row.Cells[level]), message.Levels, message.Places)
			same(t, where, spans[0], "fields", doctable.Code(row.Cells[fields]), message.Fields, message.Places)
		}
	}
	for text, message := range inCode {
		if !onPage[text] {
			t.Errorf("%s lacks %q (levels %q, fields %q; %s)", logsDoc, text, message.Levels, message.Fields, strings.Join(message.Places, ", "))
		}
	}
	if t.Failed() {
		t.Log("the comment above source in docs_test.go says what this test reads of the page")
	}
}

func same(t *testing.T, where, text, what string, onPage, inCode, places []string) {
	t.Helper()
	if !slices.Equal(slices.Sorted(slices.Values(onPage)), slices.Sorted(slices.Values(inCode))) {
		t.Errorf("%s: the %s of %q are %q on the page, %q in the code (%s)", where, what, text, onPage, inCode, strings.Join(places, ", "))
	}
}

// Files that the build tags leave out log nothing, but for those that only a
// test build has.
func TestNoLogMessageIsInAFileThatWasNotRead(t *testing.T) {
	messages(t)
	for _, path := range omitted {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if text := string(data); strings.Contains(text, `"log/slog"`) && !strings.Contains(text, "//go:build gonnfaults\n") {
			t.Errorf("%s uses log/slog, and TestTheReferenceDocHasEveryLogMessage does not read it on this system", path)
		}
	}
}

// matcher returns a pattern for a line that begins with text; its group is where
// the fields begin.
func matcher(text string) *regexp.Regexp {
	return regexp.MustCompile("^" + strings.ReplaceAll(regexp.QuoteMeta(text), Unknown, ".+") + "($|[ ,])")
}

var (
	quotedLine  = regexp.MustCompile("\\b(DEBUG|INFO|WARN|ERROR) ([a-z][^`]*)")
	quotedValue = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)
	quotedField = regexp.MustCompile(` ([a-z][a-z-]*)=`)
)

// Each log line that the docs quote with its level has a message, a level and
// fields that gonn logs. This covers the pages and the example files.
func TestQuotedLogLinesAreInTheCode(t *testing.T) {
	all := messages(t)
	checked := 0
	err := filepath.WalkDir(docs, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(data), "\n") {
			for _, quoted := range quotedLine.FindAllStringSubmatch(line, -1) {
				where, level, rest := path+":"+strconv.Itoa(i+1), quoted[1], quoted[2]
				var message *Message
				var fields string
				for _, candidate := range all {
					// A sentence may quote only the first words.
					end := []int{0, 0, len(rest)}
					if !strings.HasPrefix(candidate.Text, rest) {
						end = matcher(candidate.Text).FindStringSubmatchIndex(rest)
					}
					if end != nil && (message == nil || len(candidate.Text) > len(message.Text)) {
						message, fields = &candidate, rest[end[2]:]
					}
				}
				checked++
				if message == nil {
					t.Errorf("%s: gonn does not log %q", where, rest)
					continue
				}
				if !slices.Contains(message.Levels, level) {
					t.Errorf("%s: %q has the levels %q, not %s", where, message.Text, message.Levels, level)
				}
				for _, field := range quotedField.FindAllStringSubmatch(quotedValue.ReplaceAllString(fields, ""), -1) {
					if !slices.Contains(message.Fields, field[1]) && !slices.Contains(message.Fields, Unknown) {
						t.Errorf("%s: %q has no field %s", where, message.Text, field[1])
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 30 {
		t.Errorf("found only %d quoted log lines in %s", checked, docs)
	}
}

// The messages in chapter 11 and in the alert rules are messages of the code, or
// the first words of some.
func TestNamedLogMessagesAreInTheCode(t *testing.T) {
	all := messages(t)
	check := func(where, named string) {
		t.Helper()
		if !slices.ContainsFunc(all, func(m Message) bool { return m.Text == named || strings.HasPrefix(m.Text, named) }) {
			t.Errorf("%s: gonn logs nothing that begins with %q", where, named)
		}
	}

	const monitoring = docs + "/handbook/11-monitoring.md"
	tables, err := doctable.Read(monitoring)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, table := range tables {
		if table.Heading != "Logs" || table.Column("Message") < 0 {
			continue
		}
		found = true
		for _, row := range table.Rows {
			for _, named := range doctable.Code(row.Cells[table.Column("Message")]) {
				if !strings.HasPrefix(named, "http: ") { // Go's web server logs these.
					check(monitoring+":"+strconv.Itoa(row.Line), named)
				}
			}
		}
	}
	if !found {
		t.Errorf("%s has no table of messages under Logs", monitoring)
	}

	inQuotes := regexp.MustCompile(`'([a-z][^']*)'`)
	for _, name := range []string{"alerts.yml", "alerts_test.yml"} {
		path := docs + "/examples/prometheus/" + name
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for i, line := range strings.Split(string(data), "\n") {
			if !strings.Contains(line, "in the log") {
				continue
			}
			for _, named := range inQuotes.FindAllStringSubmatch(line, -1) {
				found = true
				check(path+":"+strconv.Itoa(i+1), named[1])
			}
		}
		if !found {
			t.Errorf("%s names no log message", path)
		}
	}
}
