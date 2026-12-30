package admission_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func (s *reviewSite) review(id string, approve bool) {
	s.t.Helper()
	var err error
	if approve {
		_, err = s.service.RecordAppliedCheckgroups(s.t.Context(), []string{id})
	} else {
		_, err = s.service.ReviewControl(s.t.Context(), []string{id}, false)
	}
	if err != nil {
		s.t.Fatal(err)
	}
}

// Once a checkgroups is approved, a later one for its scope with a
// smaller serial or none is not listed and is logged, while an equal or
// larger one is (RFC 5537 §5.2.3). Another scope, a sub-hierarchy
// included, is not affected.
func TestApprovedCheckgroupsSerialIsRemembered(t *testing.T) {
	const older = "checkgroups older than the applied one, not listed"
	for _, tc := range []struct {
		name, control string
		listed        bool
		logged        string
	}{
		{"smaller", "checkgroups comp #9", false, "serial=9 applied-serial=10"},
		{"none", "checkgroups comp", false, "serial=none applied-serial=10"},
		{"equal", "checkgroups comp #010", true, ""},
		{"larger", "checkgroups comp #123456789012345678901234567890", true, ""},
		{"sub-hierarchy", "checkgroups comp.lang #1", true, ""},
		{"wider scope", "checkgroups comp news #1", true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logged := captureLog(t)
			s := newReviewSite(t, 100)
			s.carry("comp.lang.go")
			before := s.groupFile()
			day := time.Unix(1740000000, 0)
			s.acceptCheckgroups("<applied@example.net>", "checkgroups comp #10", day, "comp.lang.go\tGo\r\n")
			s.review("<applied@example.net>", true)
			if got, want := s.list(), "pending: 0 of at most 100\napplied checkgroups comp #10\n"; got != want {
				t.Fatalf("list after approve = %q, want %q", got, want)
			}
			if s.groupFile() != before {
				t.Fatal("approving a checkgroups changed the catalogue")
			}
			// A later Date does not help an older serial.
			s.acceptCheckgroups("<later@example.net>", tc.control, day.Add(time.Hour), "comp.lang.go\tGo\r\n")
			if listed := strings.Contains(s.list(), "<later@example.net>"); listed != tc.listed {
				t.Errorf("listed = %v, want %v", listed, tc.listed)
			}
			want := 1
			if tc.listed {
				want = 0
			}
			if got := logged.count(older); got != want {
				t.Errorf("%d log lines, want %d", got, want)
			}
			if !tc.listed && logged.count("level=INFO msg=\""+older+"\" message-id=<later@example.net> scope=comp "+tc.logged) != 1 {
				t.Errorf("log lacks scope and serials %q", tc.logged)
			}
		})
	}
}

// Ignoring a checkgroups records nothing, nor does approving one without
// a serial, so an older one is listed afterwards.
func TestUnrecordedCheckgroupsSerial(t *testing.T) {
	for _, tc := range []struct {
		name, control string
		approve       bool
	}{
		{"ignored", "checkgroups comp #10", false},
		{"approved without a serial", "checkgroups comp", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newReviewSite(t, 100)
			s.carry("comp.lang.go")
			day := time.Unix(1740000000, 0)
			s.acceptCheckgroups("<first@example.net>", tc.control, day, "comp.lang.go\tGo\r\n")
			s.review("<first@example.net>", tc.approve)
			if got, want := s.list(), "pending: 0 of at most 100\n"; got != want {
				t.Fatalf("list = %q, want %q", got, want)
			}
			s.acceptCheckgroups("<nine@example.net>", "checkgroups comp #9", day, "comp.lang.go\tGo\r\n")
			if !strings.Contains(s.list(), "<nine@example.net>\tcheckgroups comp #9\tnot checked\n") {
				t.Fatalf("not listed: %q", s.list())
			}
		})
	}
}

// The list's data holds what its text does: the pending controls and the
// applied serials, which --limit does not cut.
func TestControlListData(t *testing.T) {
	s := newReviewSite(t, 100)
	s.carry("comp.lang.go")
	day := time.Unix(1740000000, 0)
	s.acceptCheckgroups("<applied@example.net>", "checkgroups comp #10", day, "comp.lang.go\tGo\r\n")
	s.review("<applied@example.net>", true)
	s.acceptCheckgroups("<news@example.net>", "checkgroups news #3", day, "news.admin\tAdmin\r\n")
	s.accept("<ng@example.net>", "newgroup comp.new moderated")
	list, err := s.service.ListControls(t.Context(), []string{"1"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := list.Text(), "pending: 2 of at most 100, listing the first 1\n"+
		"<news@example.net>\tcheckgroups news #3 (new to this site: news)\tnot checked\napplied checkgroups comp #10\n"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
	if list, err = s.service.ListControls(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"pending_count":2,"pending_limit":100,"pending":[` +
		`{"message_id":"\u003cnews@example.net\u003e","command":"checkgroups","scope":"news","moderated":false,"serial":"3","new_hierarchies":["news"],"signature":{"state":"not checked"},` +
		`"sender":"Hierarchy Admin \u003cadmin@example.net\u003e","posted":"2025-02-19T21:20:00Z","received":"2025-02-21T07:30:01Z"},` +
		`{"message_id":"\u003cng@example.net\u003e","command":"newgroup","scope":"comp.new","moderated":true,"signature":{"state":"not checked"},"received":"2025-02-21T07:30:02Z",` +
		`"effect":{"kind":"add","after":{"name":"comp.new","moderated":true,"submission":"wrapped"}}}],` +
		`"applied_checkgroups":[{"scope":"comp","serial":"10"}]}`
	if string(encoded) != want {
		t.Errorf("JSON = %s\nwant %s", encoded, want)
	}
}

// A replay that arrives while the operator approves never gets listed:
// before the approval the pending entry is newer, after it the recorded
// serial is.
func TestReplayDuringApprovalIsNotListed(t *testing.T) {
	s := newReviewSite(t, 100)
	s.carry("comp.lang.go")
	day := time.Unix(1740000000, 0)
	for round := range 20 {
		approved := fmt.Sprintf("<applied%d@example.net>", round)
		s.acceptCheckgroups(approved, fmt.Sprintf("checkgroups comp #%d", round+10), day, "comp.lang.go\tGo\r\n")
		done := make(chan error, 1)
		go func() {
			_, err := s.service.RecordAppliedCheckgroups(t.Context(), []string{approved})
			done <- err
		}()
		for i := range 5 {
			s.acceptCheckgroups(fmt.Sprintf("<replay%d.%d@example.net>", round, i), "checkgroups comp #9", day, "comp.lang.go\tGo\r\n")
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if got := s.list(); strings.Contains(got, "replay") {
			t.Fatalf("round %d: a replay is listed: %q", round, got)
		}
	}
}

// Once a wrong serial is forgotten, a smaller one for the scope is listed
// again. The scope may be written in any order, as one argument or
// several; the groups and the pending entries stay.
func TestForgetAppliedCheckgroups(t *testing.T) {
	for _, args := range [][]string{{"!comp.lang", "comp", "news"}, {"news comp !comp.lang"}, {"news", "!comp.lang", "comp"}} {
		t.Run(strings.Join(args, ","), func(t *testing.T) {
			s := newReviewSite(t, 100)
			s.carry("comp.misc")
			day := time.Unix(1740000000, 0)
			s.acceptCheckgroups("<wrong@example.net>", "checkgroups comp news !comp.lang #99999999999999999999999", day, "comp.misc\tMisc\r\n")
			s.review("<wrong@example.net>", true)
			s.acceptCheckgroups("<other@example.net>", "checkgroups comp #5", day, "comp.misc\tMisc\r\n")
			before := s.groupFile()
			got, err := s.service.ForgetAppliedCheckgroups(t.Context(), args)
			if want := "forgot checkgroups !comp.lang comp news #99999999999999999999999\n"; err != nil || got != want {
				t.Fatalf("forget = %q, %v; want %q", got, err, want)
			}
			s.acceptCheckgroups("<right@example.net>", "checkgroups comp news !comp.lang #7", day, "comp.misc\tMisc\r\n")
			list := s.list()
			for _, want := range []string{"<other@example.net>", "<right@example.net>"} {
				if !strings.Contains(list, want) {
					t.Errorf("list lacks %s: %q", want, list)
				}
			}
			if strings.Contains(list, "applied checkgroups") || s.groupFile() != before {
				t.Errorf("serial kept or groups changed: %q", list)
			}
		})
	}
}

// Forgetting names a scope with a recorded serial exactly; anything else
// is refused and forgets nothing.
func TestForgetAppliedCheckgroupsRefusals(t *testing.T) {
	s := newReviewSite(t, 100)
	s.carry("comp.misc")
	s.acceptCheckgroups("<applied@example.net>", "checkgroups comp #10", time.Unix(1740000000, 0), "comp.misc\tMisc\r\n")
	s.review("<applied@example.net>", true)
	before := s.list()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "scope"},
		{[]string{"!comp"}, "scope"},
		{[]string{"<applied@example.net>"}, "scope"},
		{[]string{"comp.misc"}, "no applied checkgroups serial for comp.misc"},
		{[]string{"comp", "news"}, "no applied checkgroups serial for comp news"},
	} {
		if got, err := s.service.ForgetAppliedCheckgroups(t.Context(), tc.args); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("forget %q = %q, %v; want an error with %q", tc.args, got, err, tc.want)
		}
	}
	if got := s.list(); got != before {
		t.Errorf("list = %q, want %q", got, before)
	}
}
