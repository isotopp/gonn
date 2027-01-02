package management

import (
	"fmt"
	"strings"

	"github.com/isotopp/gonn/internal/articles"
)

// ArticleStoreStats is the size of the article store and what it has written
// since the daemon started.
type ArticleStoreStats struct {
	SizeBytes              *int64  `json:"size_bytes"`
	SizeBytesError         string  `json:"size_bytes_error,omitempty"`
	LogWrittenBytes        int64   `json:"log_written_bytes"`
	FlushWrittenBytes      int64   `json:"flush_written_bytes"`
	CompactionWrittenBytes int64   `json:"compaction_written_bytes"`
	CompactionDebtBytes    *uint64 `json:"compaction_debt_bytes"`
	CompactionDebtError    string  `json:"compaction_debt_bytes_error,omitempty"`
}

func articleStoreStats(d articles.DiskStats) ArticleStoreStats {
	out := ArticleStoreStats{LogWrittenBytes: d.Logged, FlushWrittenBytes: d.Flushed, CompactionWrittenBytes: d.Compacted}
	if d.SizeErr != nil {
		out.SizeBytesError = d.SizeErr.Error()
	} else {
		out.SizeBytes = &d.Size
	}
	if d.CompactionDebtErr != nil {
		out.CompactionDebtError = d.CompactionDebtErr.Error()
	} else {
		out.CompactionDebtBytes = &d.CompactionDebt
	}
	return out
}

// text is the lines of gonn stats.
func (a ArticleStoreStats) text() string {
	size, debt := "unknown ("+oneLine(a.SizeBytesError)+")", "unknown ("+oneLine(a.CompactionDebtError)+")"
	if a.SizeBytes != nil {
		size = fmt.Sprint(*a.SizeBytes)
	}
	if a.CompactionDebtBytes != nil {
		debt = fmt.Sprint(*a.CompactionDebtBytes)
	}
	return fmt.Sprintf("article store size bytes: %s\narticle store log written bytes: %d\narticle store flush written bytes: %d\narticle store compaction written bytes: %d\narticle store compaction debt bytes: %s\n",
		size, a.LogWrittenBytes, a.FlushWrittenBytes, a.CompactionWrittenBytes, debt)
}

// articleStoreSeries renders the Prometheus series. A gauge that could not
// be read is left out.
func articleStoreSeries(d articles.DiskStats) string {
	var out strings.Builder
	metric := func(name, kind, help string) {
		fmt.Fprintf(&out, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
	}
	metric("gonn_article_store_size_bytes", "gauge", "Length of all files of the article store.")
	if d.SizeErr == nil {
		fmt.Fprintf(&out, "gonn_article_store_size_bytes %d\n", d.Size)
	}
	metric("gonn_article_store_written_bytes_total", "counter", "Bytes the article store wrote to its files: commits to the log, flushes from memory to tables, and compactions.")
	for _, w := range []struct {
		source string
		value  int64
	}{{"log", d.Logged}, {"flush", d.Flushed}, {"compaction", d.Compacted}} {
		fmt.Fprintf(&out, "gonn_article_store_written_bytes_total{source=%q} %d\n", w.source, w.value)
	}
	metric("gonn_article_store_compaction_debt_bytes", "gauge", "Estimate of the bytes that compactions of the article store still have to rewrite.")
	if d.CompactionDebtErr == nil {
		fmt.Fprintf(&out, "gonn_article_store_compaction_debt_bytes %d\n", d.CompactionDebt)
	}
	return out.String()
}
