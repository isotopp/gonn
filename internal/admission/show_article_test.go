package admission

import (
	"runtime"
	"strings"
	"testing"
)

// Quotations inside each other make a text a hundred times as long as the article. Only
// what is shown of it is made.
func TestADeepQuotationTakesNoMemoryForWhatIsNotShown(t *testing.T) { // Not parallel: it counts what all allocate.
	raw := []byte("From: a@example.net\r\nMIME-Version: 1.0\r\nContent-Type: text/html\r\n\r\n" +
		strings.Repeat("<blockquote>", 100) + strings.Repeat("a<br>", 200_000))
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	shown := showArticle(raw)
	runtime.ReadMemStats(&after)
	if !shown.Cut || len(shown.Text) > maxShownText || len(shown.Text) < maxShownText-200 || !strings.HasPrefix(shown.Text, strings.Repeat(">", 100)+" a\n>") {
		t.Errorf("%d bytes, cut: %v, %.120q", len(shown.Text), shown.Cut, shown.Text)
	}
	if took := after.TotalAlloc - before.TotalAlloc; took > 20<<20 {
		t.Errorf("an article of %d bytes took %d bytes of memory", len(raw), took)
	}
}
