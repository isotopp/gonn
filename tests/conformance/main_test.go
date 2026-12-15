//go:build conformance

package conformance

import (
	"fmt"
	"os"
	"testing"
)

// TestMain writes the run's report after the tests.
func TestMain(m *testing.M) {
	code := m.Run()
	for i := len(runCleanups) - 1; i >= 0; i-- {
		runCleanups[i]()
	}
	path, err := writeReport()
	switch {
	case err != nil:
		fmt.Fprintf(os.Stderr, "conformance report: %v\n", err)
		code = max(code, 1)
	case path != "":
		fmt.Printf("conformance report: %s\n", path)
	}
	os.Exit(code)
}
