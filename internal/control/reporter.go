package control

import "context"

// Reporter takes what a long action says while it runs. An action gets it from its
// context with ReporterOf, and calls it from any goroutine and with any lock. No call
// waits for whoever listens.
type Reporter interface {
	// Progress says that done of total steps are finished. total is 0 if nobody
	// knows it. An action with many quick steps calls it once for each batch.
	Progress(done, total int64)
	// Result adds one result, which is sent as JSON. An action may add more than are
	// kept.
	Result(result any)
}

type reporterKey struct{}

// WithReporter returns a context whose action reports to reporter.
func WithReporter(ctx context.Context, reporter Reporter) context.Context {
	return context.WithValue(ctx, reporterKey{}, reporter)
}

// ReporterOf returns the reporter of an action's context. Without one, such as for a
// command, it returns one that forgets everything.
func ReporterOf(ctx context.Context) Reporter {
	if reporter, ok := ctx.Value(reporterKey{}).(Reporter); ok {
		return reporter
	}
	return noReporter{}
}

type noReporter struct{}

func (noReporter) Progress(int64, int64) {}
func (noReporter) Result(any)            {}
