//go:build conformance

package conformance

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// runID makes this run's Message-IDs unique, so no site needs a reset
// between runs.
var runID = newRunID()

func newRunID() string {
	var b [5]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// messageID returns a Message-ID unique to this run, naming the case.
func messageID(tag string) string {
	return "<" + tag + "." + runID + "@conformance.test>"
}

// testArticle returns a minimal valid article for group, with a Message-ID
// unique to this run.
func testArticle(group, tag string) (id string, article []byte) {
	id = messageID(tag)
	return id, []byte("Path: not-for-mail\r\n" +
		"From: Harness <harness@conformance.test>\r\n" +
		"Newsgroups: " + group + "\r\n" +
		"Subject: conformance " + tag + "\r\n" +
		"Message-ID: " + id + "\r\n" +
		"Date: " + time.Now().UTC().Format("Mon, 02 Jan 2006 15:04:05 -0700") + "\r\n" +
		"\r\n" +
		"Conformance check " + tag + ", run " + runID + ".\r\n")
}

// report collects one row per check of a run.
type report struct {
	mu   sync.Mutex
	rows []reportRow
}

type reportRow struct {
	test   string
	check  string
	result string
	detail string
}

// The results of a row. A difference between gonn and INN is a finding of
// the run, not a failure of the harness.
const (
	resultPass   = "pass"
	resultDiffer = "differ"
	resultFail   = "FAIL"
)

func (r *report) add(test, check, result, detail string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rows = append(r.rows, reportRow{test, check, result, detail})
}

func (r *report) markdown(revision, run string, at time.Time) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Parallel tests add rows as they go; the report keeps each test's rows
	// together, in the order the test added them.
	slices.SortStableFunc(r.rows, func(a, b reportRow) int { return strings.Compare(a.test, b.test) })
	counts := make(map[string]int)
	for _, row := range r.rows {
		counts[row.result]++
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Conformance run %s\n\n", run)
	fmt.Fprintf(&b, "Revision `%s`, run id `%s`, %s. %d passed, %d differ, %d failed.\n\n", revision, run, at.UTC().Format(time.RFC3339), counts[resultPass], counts[resultDiffer], counts[resultFail])
	b.WriteString("| Check | Result | Detail |\n|---|---|---|\n")
	for _, row := range r.rows {
		fmt.Fprintf(&b, "| %s | %s | %s |\n", cell(row.check), row.result, cell(row.detail))
	}
	return b.String()
}

func cell(text string) string {
	return strings.NewReplacer("|", `\|`, "\r\n", " ", "\n", " ", "\r", " ").Replace(text)
}

// runReport is the report of this run, written after the tests.
var runReport report

// check records a row in the run's report, and fails the test unless pass.
func check(t *testing.T, name string, pass bool, detail string) {
	t.Helper()
	result := resultPass
	if !pass {
		result = resultFail
	}
	runReport.add(t.Name(), name, result, detail)
	if !pass {
		t.Errorf("%s: %s", name, detail)
	}
}

// compared records a comparison of gonn with INN in the run's report: a
// pass when the two agree, else a difference. It never fails the test.
func compared(t *testing.T, name string, same bool, detail string) {
	t.Helper()
	result := resultPass
	if !same {
		result = resultDiffer
		t.Logf("difference: %s: %s", name, detail)
	}
	runReport.add(t.Name(), name, result, detail)
}

// revision names the checked-out commit, with -dirty for local changes.
func revision() string {
	out, err := exec.Command("git", "describe", "--always", "--dirty", "--abbrev=12").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

// writeReport writes the run's report when there are rows and a place for
// it, and returns the path.
func writeReport() (string, error) {
	dir := os.Getenv("GONN_CONFORMANCE_DIR")
	if dir == "" || len(runReport.rows) == 0 {
		return "", nil
	}
	now := time.Now().UTC()
	path := os.Getenv("GONN_CONFORMANCE_REPORT")
	if path == "" {
		path = filepath.Join(dir, "reports", now.Format("20060102T150405Z")+"-"+runID+".md")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	return path, os.WriteFile(path, []byte(runReport.markdown(revision(), runID, now)), 0o644)
}
