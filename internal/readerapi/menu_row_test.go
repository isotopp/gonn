package readerapi

import (
	"runtime"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/reader"
)

// A search and a menu keep many rows. A row must not keep the article it is from.
func TestRowsKeepNoArticle(t *testing.T) {
	const count, size = 64, 1 << 20
	for name, header := range map[string]string{
		"references":  "References: <a@x> " + strings.Repeat("<b@x> ", size/6),
		"a reference": "References: <a@x> " + strings.Repeat("x", size),
		"subject":     "Subject: " + strings.Repeat("a", size),
		"short ones":  "Subject: Tea\r\nFrom: Anna <anna@x>\r\nReferences: <a@x>\r\nX-Long: " + strings.Repeat("x", size),
	} {
		rows := make([]menuRow, count)
		before := heap()
		for i := range rows {
			rows[i] = newMenuRow(reader.Article{MessageID: "<c@x>", Raw: []byte(header + "\r\n\r\nText\r\n")})
		}
		if grown := heap() - before; grown > count*size/4 {
			t.Errorf("%s: %d rows keep %d KiB", name, count, grown>>10)
		}
		runtime.KeepAlive(rows)
	}
}

// heap returns the bytes in use.
func heap() int64 {
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return int64(stats.HeapAlloc)
}
