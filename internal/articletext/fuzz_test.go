package articletext_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// FuzzDecode checks what holds for every article. Run it with
//
//	go test -fuzz FuzzDecode -fuzztime 10m ./internal/articletext
func FuzzDecode(f *testing.F) {
	files, err := filepath.Glob("testdata/*.eml")
	if err != nil || len(files) == 0 {
		f.Fatalf("no articles in testdata: %v", err)
	}
	for _, file := range files {
		f.Add(readArticle(f, file), "")
	}
	for _, test := range hostile {
		f.Add([]byte(test.start+strings.Repeat(test.repeated, 3)), "koi8-r")
	}
	f.Add([]byte("Subject: \x1b$B\x1b(B\r\n\r\n\x1b$BF|K\\"), "iso-2022-jp")
	f.Add([]byte("Subject: a\r\n\r\na\x00b\x00"), "utf-16le")
	f.Fuzz(func(t *testing.T, raw []byte, charset string) {
		start := time.Now()
		checkResult(t, raw, charset)
		// Far more than needed, since the machine may be busy.
		if took := time.Since(start); took > time.Second+time.Duration(len(raw))*10*time.Microsecond {
			t.Errorf("%d bytes took %v", len(raw), took)
		}
	})
}
