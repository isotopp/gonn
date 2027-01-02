package management

import (
	"fmt"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/headerfollow"
)

// SearchStatus is the reply of gonn search status: the header file, how far it is
// behind filing, and the searches since the daemon started.
type SearchStatus struct {
	Enabled bool `json:"enabled"`
	// State is a headerfollow.State. Reason is why it is paused or failed, or why the
	// file is made although there was one.
	State    string `json:"state"`
	Reason   string `json:"reason"`
	Complete bool   `json:"complete"`

	Rows      int   `json:"rows"`
	SizeBytes int64 `json:"size_bytes"`
	Segments  int   `json:"segments"`
	// OldestArrived and NewestArrived are null in a file without rows.
	OldestArrived *time.Time `json:"oldest_arrived"`
	NewestArrived *time.Time `json:"newest_arrived"`

	// BehindArticles and LagSeconds are null while search is off, and if the
	// article store could not be asked.
	BehindArticles      *int64   `json:"behind_articles"`
	BehindArticlesError string   `json:"behind_articles_error,omitempty"`
	LagSeconds          *float64 `json:"lag_seconds"`
	LagSecondsError     string   `json:"lag_seconds_error,omitempty"`

	DamagedBlocks   int `json:"damaged_blocks"`
	MissingSegments int `json:"missing_segments"`
	// UnreadableArticles are not in the file because the disk failed to read them.
	UnreadableArticles int64 `json:"unreadable_articles"`

	// Rebuild is null unless a new file is being made. All values above are those
	// of the file in use.
	Rebuild *SearchRebuild `json:"rebuild"`

	Searches SearchCounts `json:"searches"`
	Threads  SearchCounts `json:"threads"`
}

// SearchRebuild is how far a new header file is, which is made beside the one in
// use. BehindArticles is what it still has to look at.
type SearchRebuild struct {
	Started        time.Time `json:"started"`
	Rows           int       `json:"rows"`
	SizeBytes      int64     `json:"size_bytes"`
	BehindArticles int64     `json:"behind_articles"`
}

// SearchCounts counts searches or thread lookups by result. Duration is the time of
// those with the result OK.
type SearchCounts struct {
	OK       int64   `json:"ok"`
	Failed   int64   `json:"failed"`
	Aborted  int64   `json:"aborted"`
	Duration Latency `json:"duration"`
}

// SearchStatusOf makes the reply from what Follower.Stats returned.
func SearchStatusOf(stats headerfollow.Stats, err error) SearchStatus {
	out := SearchStatus{
		Enabled: stats.Enabled, State: stats.State.String(), Reason: stats.Reason, Complete: stats.Complete,
		Rows: stats.File.Rows, SizeBytes: stats.File.Bytes, Segments: stats.File.Segments,
		DamagedBlocks: stats.File.DamagedBlocks, MissingSegments: stats.File.MissingSegments, UnreadableArticles: stats.Unreadable,
		Searches: searchCounts(stats.Searches), Threads: searchCounts(stats.Threads),
	}
	arrived := func(at time.Time) *time.Time {
		if at.IsZero() {
			return nil
		}
		at = at.UTC()
		return &at
	}
	out.OldestArrived, out.NewestArrived = arrived(stats.File.Oldest), arrived(stats.File.Newest)
	if r := stats.Rebuild; r != nil {
		out.Rebuild = &SearchRebuild{Started: r.Began.UTC(), Rows: r.Rows, SizeBytes: r.Bytes, BehindArticles: r.Behind}
	}
	switch {
	case err != nil:
		out.BehindArticlesError, out.LagSecondsError = err.Error(), err.Error()
	case stats.Enabled:
		lag := stats.Lag.Seconds()
		out.BehindArticles, out.LagSeconds = &stats.Behind, &lag
	}
	return out
}

func searchCounts(q headerfollow.Questions) SearchCounts {
	return SearchCounts{OK: q.Answered.Count, Failed: q.Failed, Aborted: q.Aborted, Duration: latencyOf(q.Answered)}
}

// Text reports the status as stable "name: value" lines.
func (s SearchStatus) Text() string {
	var out strings.Builder
	search, complete, state := "off", "no", s.State
	if s.Enabled {
		search = "on"
	}
	if s.Complete {
		complete = "yes"
	}
	if s.Reason != "" {
		state += "; reason: " + oneLine(s.Reason)
	}
	arrived := func(at *time.Time) string {
		if at == nil {
			return "none"
		}
		return at.Format(time.RFC3339)
	}
	fmt.Fprintf(&out, "search: %s\nstate: %s\ncomplete: %s\nrows: %d\nsize bytes: %d\nsegments: %d\noldest arrived: %s\nnewest arrived: %s\n",
		search, state, complete, s.Rows, s.SizeBytes, s.Segments, arrived(s.OldestArrived), arrived(s.NewestArrived))
	behind, lag := "none", "none"
	if s.BehindArticlesError != "" {
		behind = "unknown (" + oneLine(s.BehindArticlesError) + ")"
	} else if s.BehindArticles != nil {
		behind = fmt.Sprint(*s.BehindArticles)
	}
	if s.LagSecondsError != "" {
		lag = "unknown (" + oneLine(s.LagSecondsError) + ")"
	} else if s.LagSeconds != nil {
		unit, by := time.Millisecond, duration(*s.LagSeconds)
		if by >= time.Minute {
			unit = time.Second
		}
		lag = by.Round(unit).String()
	}
	fmt.Fprintf(&out, "behind articles: %s\nlag: %s\ndamaged blocks: %d\nmissing segments: %d\nunreadable articles: %d\n", behind, lag, s.DamagedBlocks, s.MissingSegments, s.UnreadableArticles)
	if r := s.Rebuild; r != nil {
		fmt.Fprintf(&out, "rebuild: running\nrebuild started: %s\nrebuild rows: %d\nrebuild size bytes: %d\nrebuild behind articles: %d\n",
			r.Started.Format(time.RFC3339), r.Rows, r.SizeBytes, r.BehindArticles)
	} else {
		out.WriteString("rebuild: none\n")
	}
	for _, asked := range []struct {
		plural, one string
		counts      SearchCounts
	}{{"searches", "search", s.Searches}, {"thread lookups", "thread lookup", s.Threads}} {
		fmt.Fprintf(&out, "%s ok: %d\n%s failed: %d\n%s aborted: %d\n",
			asked.plural, asked.counts.OK, asked.plural, asked.counts.Failed, asked.plural, asked.counts.Aborted)
		out.WriteString(asked.counts.Duration.text(asked.one))
	}
	return out.String()
}

// searchSeries renders the Prometheus series of the header file. A gauge without a
// value is left out.
func searchSeries(stats headerfollow.Stats, err error) string {
	var out strings.Builder
	metric := func(name, kind, help string) {
		fmt.Fprintf(&out, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
	}
	gauge := func(name, help string, value any, known bool) {
		metric(name, "gauge", help)
		if known {
			fmt.Fprintf(&out, "%s %v\n", name, value)
		}
	}
	metric("gonn_search_state", "gauge", "State of the header file that searches read: the series of the current state is 1, the others 0.")
	for _, state := range headerfollow.States {
		value := 0
		if state == stats.State {
			value = 1
		}
		fmt.Fprintf(&out, "gonn_search_state{state=%q} %d\n", state.String(), value)
	}
	complete := 0
	if stats.Complete {
		complete = 1
	}
	file := stats.File
	gauge("gonn_search_complete", "1 if the header file has all articles but the latest, else 0.", complete, true)
	gauge("gonn_search_rows", "Rows of the header file, one for each article.", file.Rows, true)
	gauge("gonn_search_size_bytes", "Length of the header file.", file.Bytes, true)
	gauge("gonn_search_segments", "Segments of the header file.", file.Segments, true)
	gauge("gonn_search_oldest_arrival_seconds", "Arrival of the oldest article in the header file since the Unix epoch.", file.Oldest.Unix(), !file.Oldest.IsZero())
	gauge("gonn_search_newest_arrival_seconds", "Arrival of the newest article in the header file since the Unix epoch.", file.Newest.Unix(), !file.Newest.IsZero())
	known := err == nil && stats.Enabled
	gauge("gonn_search_behind_articles", "Articles filed that the header file does not have yet, rejected ones included.", stats.Behind, known)
	gauge("gonn_search_lag_seconds", "Time since the first article arrived that the header file does not have yet, or 0.", stats.Lag.Seconds(), known)
	gauge("gonn_search_damaged_blocks", "Blocks of the header file that could not be read. Searches find nothing in them.", file.DamagedBlocks, true)
	gauge("gonn_search_missing_segments", "Segments of the header file that are gone between others.", file.MissingSegments, true)
	gauge("gonn_search_unreadable_articles", "Articles that the header file lacks because the disk failed to read them.", stats.Unreadable, true)
	rebuild, running := stats.Rebuild, 1
	if rebuild == nil {
		rebuild, running = &headerfollow.Rebuild{}, 0
	}
	gauge("gonn_search_rebuild_running", "1 while a new header file is made beside the one in use, else 0.", running, true)
	gauge("gonn_search_rebuild_rows", "Rows of the new header file.", rebuild.Rows, running == 1)
	gauge("gonn_search_rebuild_size_bytes", "Length of the new header file.", rebuild.Bytes, running == 1)
	gauge("gonn_search_rebuild_behind_articles", "Articles that the new header file has yet to look at, rejected ones included.", rebuild.Behind, running == 1)
	kinds := []struct {
		name  string
		asked headerfollow.Questions
	}{{"search", stats.Searches}, {"thread", stats.Threads}}
	metric("gonn_searches_total", "counter", "Searches and thread lookups in the header file, by result.")
	for _, kind := range kinds {
		fmt.Fprintf(&out, "gonn_searches_total{kind=%[1]q,result=\"ok\"} %[2]d\ngonn_searches_total{kind=%[1]q,result=\"failed\"} %[3]d\ngonn_searches_total{kind=%[1]q,result=\"aborted\"} %[4]d\n",
			kind.name, kind.asked.Answered.Count, kind.asked.Failed, kind.asked.Aborted)
	}
	metric("gonn_search_duration_seconds", "histogram", "Time of each search and thread lookup in the header file with the result ok.")
	for _, kind := range kinds {
		writeHistogram(&out, "gonn_search_duration_seconds", fmt.Sprintf("kind=%q", kind.name), kind.asked.Answered)
	}
	return out.String()
}
