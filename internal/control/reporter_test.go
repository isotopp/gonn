package control_test

import (
	"testing"

	"github.com/isotopp/gonn/internal/control"
)

type counter struct{ progress, results int }

func (c *counter) Progress(int64, int64) { c.progress++ }
func (c *counter) Result(any)            { c.results++ }

// An action reports in the same way to a job and to a command, which does not listen.
func TestReporterOf(t *testing.T) {
	t.Parallel()
	nobody := control.ReporterOf(t.Context())
	nobody.Progress(1, 2)
	nobody.Result("x")
	got := new(counter)
	reporter := control.ReporterOf(control.WithReporter(t.Context(), got))
	reporter.Progress(1, 2)
	reporter.Result("x")
	if *got != (counter{1, 1}) {
		t.Errorf("got %+v", *got)
	}
}
