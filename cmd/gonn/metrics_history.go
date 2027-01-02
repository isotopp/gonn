package main

import (
	"path/filepath"

	"github.com/isotopp/gonn/internal/faults"
	"github.com/isotopp/gonn/internal/metrichistory"
	"github.com/isotopp/gonn/internal/site"
)

// showsMetrics reports whether a web interface is on that has charts, for which gonn
// keeps the history of its metrics. This is the only place that decides it.
func showsMetrics(web site.WebSettings) bool {
	return web.Enabled && (web.Peers || web.Admin)
}

// metricsHistoryOptions are the options of the history. The sample takes the
// daemon's mutex for a moment, as a scrape does.
func (s *daemon) metricsHistoryOptions(hooks *faults.Set, storageDir string, web site.WebSettings) metrichistory.Options {
	return metrichistory.Options{
		Path:    filepath.Join(storageDir, metrichistory.Filename),
		Enabled: showsMetrics(web), Sample: s.management.HistoryReadings, Timer: hooks.SampleTimer(),
	}
}
