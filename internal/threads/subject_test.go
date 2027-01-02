package threads_test

import (
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/threads"
)

func TestBaseSubject(t *testing.T) {
	for _, test := range []struct{ subject, want string }{
		{"", ""},
		{"Go 1.28 release candidate", "Go 1.28 release candidate"},
		// Step 1: white space becomes single spaces.
		{" a\tb\r\n  c ", "a b c"},
		// Step 2: trailers.
		{"hello (fwd) (FWD) ", "hello"},
		{"hello (fwd) there", "hello (fwd) there"},
		// Step 3: leaders.
		{"Re: hello", "hello"},
		{"re:hello", "hello"},
		{"RE : Fw: FWD: hello", "hello"},
		{"Re [2]: hello", "hello"},
		{"Re: ", ""},
		{"Re", "Re"},
		{"Regarding: hello", "Regarding: hello"},
		{"Re hello", "Re hello"},
		{"Forward: hello", "Forward: hello"},
		// Step 4: blobs, unless nothing would be left.
		{"[golang-nuts] hello", "hello"},
		{"[a] [b] Re: [c] hello", "hello"},
		{"Re: [a][b]", "[b]"},
		{"[ANNOUNCE]", "[ANNOUNCE]"},
		{"hello [2/3]", "hello [2/3]"},
		{"[a hello", "[a hello"},
		{"[a [b] c] hello", "[a [b] c] hello"},
		// Step 6: a forwarded subject in brackets.
		{"[fwd: hello]", "hello"},
		{"[list] [Fwd: Re: [fwd: [x] hello (fwd)]] (fwd)", "hello"},
		{"[fwd: hello] there", "there"},
		{"[fwd:]", ""},
		// Beyond the RFC: the German prefix. Re[2] is in the RFC already.
		{"Aw: hello", "hello"},
		{"AW: Re[2]: Aw[3]: hello", "hello"},
		{"Awful: hello", "Awful: hello"},
		{"Grüße aus Köln", "Grüße aus Köln"},
	} {
		if got := threads.BaseSubject(test.subject); got != test.want {
			t.Errorf("BaseSubject(%q) = %q; want %q", test.subject, got, test.want)
		}
	}
}

func TestSubjectKeyIgnoresCaseAndPrefixes(t *testing.T) {
	for _, same := range [][2]string{
		{"Hello World", "re: [list] hELLO wORLD"},
		{"GRÜSSE Ω", "Aw: grüsse ω"},
		{"ΣΑΣ", "σας"},
		{"Kiss", "\u212ai\u017fs"}, // The Kelvin sign and the long s.
	} {
		if a, b := threads.SubjectKey(same[0]), threads.SubjectKey(same[1]); a != b || a == "" {
			t.Errorf("keys of %q are %q, %q; want the same", same, a, b)
		}
	}
	if threads.SubjectKey("hello") == threads.SubjectKey("hello 2") {
		t.Error("different subjects have the same key")
	}
}

// A subject that repeats or nests what is removed takes time in proportion
// to its length; with quadratic work this test would take minutes.
func TestLongHostileSubjects(t *testing.T) {
	const n = 100_000
	for _, test := range []struct{ subject, want string }{
		{strings.Repeat("[a]", n), "[a]"},
		{strings.Repeat("[a]", n) + "b", "b"},
		{strings.Repeat("Re: ", n) + "b", "b"},
		{strings.Repeat("[a] Re: ", n) + "b", "b"},
		{strings.Repeat("[fwd: ", n) + "b" + strings.Repeat("]", n), "b"},
		{"b" + strings.Repeat(" (fwd)", n), "b"},
		{strings.Repeat("[", n), strings.Repeat("[", n)},
	} {
		if got := threads.BaseSubject(test.subject); got != test.want {
			t.Errorf("BaseSubject(%.20q…) = %.20q…; want %.20q", test.subject, got, test.want)
		}
	}
}
