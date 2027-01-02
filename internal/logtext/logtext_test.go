package logtext_test

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/logtext"
)

func TestCut(t *testing.T) {
	for _, test := range []struct {
		text string
		size int
		want string
	}{{"abc", 3, "abc"}, {"abcd", 3, "abc"}, {"abé", 3, "ab"}, {"é", 1, ""}, {"", 0, ""}} {
		if got := logtext.Cut(test.text, test.size); got != test.want {
			t.Errorf("Cut(%q, %d) = %q, want %q", test.text, test.size, got, test.want)
		}
	}
}

func TestValue(t *testing.T) {
	for _, short := range []string{"", "comp.lang.go", strings.Repeat("x", 200), strings.Repeat("é", 100), strings.Repeat("\x00", 50)} {
		if got := logtext.Value(short); got != short {
			t.Errorf("a value of %d bytes became %q", len(short), got)
		}
	}
	for _, part := range []string{"x", "é", "\x00", "\xff", "\u202e", `"`} {
		long := strings.Repeat(part, 120<<10)
		got := logtext.Value(long)
		quoted := len(strconv.Quote(got)) - 2
		start, cut := strings.CutSuffix(got, "…")
		if !cut || !strings.HasPrefix(long, start) || quoted > 200 || quoted < 190 {
			t.Errorf("a long value of %q became one of %d bytes, %d in quotes: %q", part, len(got), quoted, got)
		}
	}
}

func TestError(t *testing.T) {
	if logtext.Error(nil) != nil || logtext.Error(io.EOF) != io.EOF {
		t.Error("a short error is not the same")
	}
	err := logtext.Error(fmt.Errorf("%s: %w", strings.Repeat("x", 120<<10), io.EOF))
	if len(err.Error()) > 300 || !errors.Is(err, io.EOF) {
		t.Errorf("a long error became %d bytes: %v", len(err.Error()), err)
	}
}
