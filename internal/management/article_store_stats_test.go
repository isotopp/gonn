package management

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
)

// A value that cannot be read is unknown, not zero, and has no sample.
func TestArticleStoreValuesThatCannotBeRead(t *testing.T) {
	c := latencyFixture()
	c.ArticleStore = articles.DiskStats{Logged: 300, SizeErr: errors.New("read\nfailed"), CompactionDebtErr: errors.New("busy")}
	text := roundTrip(t, countersOf(c, time.Now())).Text()
	for _, want := range []string{
		"article store size bytes: unknown (read failed)\n",
		"article store log written bytes: 300\n",
		"article store compaction debt bytes: unknown (busy)\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("stats lack %q:\n%s", want, text)
		}
	}
	series := prometheusText(c)
	for _, gone := range []string{"\ngonn_article_store_size_bytes", "\ngonn_article_store_compaction_debt_bytes"} {
		if strings.Contains(series, gone) {
			t.Errorf("metrics have a sample of %s", strings.TrimSpace(gone))
		}
	}
	if !strings.Contains(series, `gonn_article_store_written_bytes_total{source="log"} 300`+"\n") {
		t.Error("metrics lack the bytes written")
	}
}
