package tests

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/spamfilter"
)

// What the spam filter counted is there after a restart, although it is written
// only once a minute.
func TestSpamIsCountedOverARestart(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	date := time.Now()
	for round := range 2 {
		stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
		t.Cleanup(stop)
		if round == 0 {
			configureIHAVEPeer(t, binary, site)
			controlTestCommand(t, binary, site, true, "group", "add", "local.counted")
		}
		in, reader := dialIHAVEPeer(t, binary, site)
		defer in.Close()
		for i := range 2 {
			id := fmt.Sprintf("<%d.%d@example.net>", round, i)
			offerArticle(t, in, reader, id, ihaveArticle(id, "local.counted", date, "", "fixture\r\n"), 235)
		}
		stop()
	}
	store, err := metadata.Open(t.Context(), filepath.Join(site, "storage", metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	settings := spamfilter.DefaultSettings()
	settings.SenderLimit = 1
	filter, err := spamfilter.Open(t.Context(), settings, store, date)
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(ihaveArticle("<next@example.net>", "local.counted", date, "", "fixture\r\n"))
	parsed, err := article.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	verdict := filter.Check(spamfilter.Article{Parsed: parsed, Raw: raw, Arrived: date})
	if len(verdict.Hits) != 1 || verdict.Hits[0].Check != spamfilter.Sender || verdict.Hits[0].Count != 5 {
		t.Errorf("the fifth article: %+v", verdict.Hits)
	}
}
