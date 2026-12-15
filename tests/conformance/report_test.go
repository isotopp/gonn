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
	r.addResult("TestB", "pipe | and\nnewline", resultFail, "got 430 | want 223")
	r.addResult("TestA", "TAKETHIS to gonn", resultPass, "239 <a@b>")
	r.addResult("TestB", "second row of TestB", resultPass, "")
	r.addResult("TestC", "gonn and INN", resultDiff, "gonn 239; INN 439")
	got := r.markdown("abc1234", "0123456789", time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC))
	for _, want := range []string{
		"# Conformance run 0123456789\n",
		"Revision `abc1234`, run id `0123456789`, 2026-12-14T10:00:00Z. 2 passed, 1 failed, 0 same, 1 differ, 0 deviate.\n",
		"| Check | Result | Detail |\n|---|---|---|\n",
		"|---|---|---|\n| TAKETHIS to gonn | pass | 239 <a@b> |\n" +
			"| pipe \\| and newline | FAIL | got 430 \\| want 223 |\n" +
			"| second row of TestB | pass |  |\n" +
			"| gonn and INN | DIFF | gonn 239; INN 439 |\n",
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
	if len(rows) != 2 || rows[0].result != resultSame || rows[1].result != resultDiff {
		t.Fatalf("rows = %+v", rows)
	}
}

// Comparison rows (same, DIFF) and RFC rows (DEVIATES) are counted apart
// and never fail the run.
func TestReportComparisonRows(t *testing.T) {
	var r report
	r.add("TestA", "smoke", true, "239")
	r.addResult("TestB", "reader: DATE", resultSame, "111")
	r.addResult("TestB", "reader: HELP", resultDiff, "INN: 100, gonn: 500")
	r.addResult("TestC", "auth: 482", resultDeviates, "gonn 500, want 482")
	got := r.markdown("abc1234", "0123456789", time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC))
	for _, want := range []string{
		"2026-12-14T10:00:00Z. 1 passed, 0 failed, 1 same, 1 differ, 1 deviate.\n",
		"| reader: DATE | same | 111 |\n",
		"| reader: HELP | DIFF | INN: 100, gonn: 500 |\n",
		"| auth: 482 | DEVIATES | gonn 500, want 482 |\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q:\n%s", want, got)
		}
	}
}
