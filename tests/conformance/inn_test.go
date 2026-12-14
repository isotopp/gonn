//go:build conformance

package conformance

import (
	"strings"
	"testing"
)

func TestINNCommandAllowsGrephistory(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"grephistory", "<a.b@conformance.test>"},
			"INNCONF=/home/kris/inn/etc/inn.conf /home/kris/inn/bin/grephistory '<a.b@conformance.test>'"},
		{[]string{"grephistory", "-t", "<x$y`z@host>"},
			"INNCONF=/home/kris/inn/etc/inn.conf /home/kris/inn/bin/grephistory -t '<x$y`z@host>'"},
	} {
		got, err := innCommand(tc.args...)
		if err != nil || got != tc.want {
			t.Errorf("innCommand(%q) = %q, %v; want %q", tc.args, got, err, tc.want)
		}
	}
}

func TestINNCommandRefusesEverythingElse(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"ctlinnd", "throttle", "x"},
		{"rm", "-rf", "/"},
		{"grephistory"},
		{"grephistory", "<a@b>", "<c@d>"},
		{"grephistory", "-x", "<a@b>"},
		{"grephistory", "a@b"},
		{"grephistory", "<a'@b>"},
		{"grephistory", "<a@b>; rm -rf ~"},
		{"grephistory", "<a b@c>"},
		{"grephistory", "<a\n@b>"},
		{"grephistory", "<>"},
		{"/home/kris/inn/bin/grephistory", "<a@b>"},
		{"grephistory;", "<a@b>"},
	} {
		if got, err := innCommand(args...); err == nil {
			t.Errorf("innCommand(%q) = %q, want a refusal", args, got)
		}
	}
}

func TestINNRunRefusesBeforeConnecting(t *testing.T) {
	inn := &INN{ssh: "/nonexistent/ssh"}
	_, err := inn.Run(t.Context(), "ctlinnd", "shutdown", "x")
	if err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("Run = %v, want a refusal", err)
	}
}
