package docsource

import (
	"slices"
	"strings"
	"testing"
)

func messagesOf(t *testing.T, name string) ([]Message, error) {
	t.Helper()
	s, _, err := Load(false, "gonn/internal/docsource/testdata/"+name)
	if err != nil {
		t.Fatal(err)
	}
	return s.Messages()
}

func TestMessagesFollowsHelpersAndLoggers(t *testing.T) {
	found, err := messagesOf(t, "messages")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range found {
		got = append(got, m.Text+": "+strings.Join(m.Levels, " ")+": "+strings.Join(m.Fields, " "))
	}
	want := []string{
		"few: INFO WARN: ",
		"made of …: ERROR: count of.error",
		"many: INFO WARN: ",
		"plain: INFO: name",
		"through a helper: WARN: error helper",
		"through a helper again: WARN: error helper",
		"with a logger: WARN: first peer second",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// What cannot be followed is an error, so that no message is missing in silence.
func TestMessagesNamesWhatItCannotFollow(t *testing.T) {
	_, err := messagesOf(t, "unknown")
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{
		"unknown.go:10: the text of the message is not known",
		"unknown.go:11: docsource cannot follow these log fields",
		"unknown.go:12: log.Print instead of log/slog",
		"unknown.go:13: docsource does not know what slog.SetLogLoggerLevel does",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q lacks %q", err, want)
		}
	}
}
