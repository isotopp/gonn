//go:build conformance

package conformance

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestMessageIDsAreUniqueToTheRun(t *testing.T) {
	if !regexp.MustCompile(`^[0-9a-f]{10}$`).MatchString(runID) {
		t.Fatalf("run id %q", runID)
	}
	a, b := messageID("smoke"), messageID("other")
	if a != "<smoke."+runID+"@conformance.test>" || a == b {
		t.Fatalf("message ids %q, %q", a, b)
	}
}

func TestReportMarkdown(t *testing.T) {
	var r report
	r.add("TestB", "pipe | and\nnewline", resultFail, "got 430 | want 223")
	r.add("TestA", "TAKETHIS to gonn", resultPass, "239 <a@b>")
	r.add("TestB", "second row of TestB", resultPass, "")
	r.add("TestC", "gonn and INN", resultDiffer, "gonn 239; INN 439")
	got := r.markdown("abc1234", "0123456789", time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC))
	for _, want := range []string{
		"# Conformance run 0123456789\n",
		"Revision `abc1234`, run id `0123456789`, 2026-12-14T10:00:00Z. 2 passed, 1 differ, 1 failed.\n",
		"| Check | Result | Detail |\n|---|---|---|\n",
		"|---|---|---|\n| TAKETHIS to gonn | pass | 239 <a@b> |\n" +
			"| pipe \\| and newline | FAIL | got 430 \\| want 223 |\n" +
			"| second row of TestB | pass |  |\n" +
			"| gonn and INN | differ | gonn 239; INN 439 |\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q:\n%s", want, got)
		}
	}
}

// A difference between the sites is a row of the report, not a failure.
func TestComparedRecordsADifferenceWithoutFailing(t *testing.T) {
	before := len(runReport.rows)
	compared(t, "same", true, "gonn 239; INN 239")
	compared(t, "not same", false, "gonn 239; INN 439")
	if t.Failed() {
		t.Fatal("compared failed the test for a difference")
	}
	runReport.mu.Lock()
	rows := append([]reportRow(nil), runReport.rows[before:]...)
	runReport.rows = runReport.rows[:before]
	runReport.mu.Unlock()
	if len(rows) != 2 || rows[0].result != resultPass || rows[1].result != resultDiffer {
		t.Fatalf("rows = %+v", rows)
	}
}
