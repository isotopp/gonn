package tests

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/spool"
)

func TestWrapSweepClearsOnlyOverwrittenReferences(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	defaultPath := filepath.Join(site, "storage", "default.cycbuff")
	if err := os.Remove(defaultPath); err != nil {
		t.Fatal(err)
	}
	if err := spool.Create(defaultPath, 16<<10); err != nil {
		t.Fatal(err)
	}
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	conn, reader := dialIHAVEPeer(t, binary, site)
	now := time.Now()
	var ids []string
	for i := range 8 {
		id := fmt.Sprintf("<wrap-%d@example.net>", i)
		ids = append(ids, id)
		offerArticle(t, conn, reader, id, ihaveArticle(id, "local.carried", now, "", strings.Repeat("x", 3000)+"\r\n"), 235)
	}
	_ = conn.Close()
	stop()

	server := retryTestServer(t, site, nil)
	buffer := server.storage.Active().Buffers["default"]
	history := server.history
	sweeper := server.storage.NewWrapSweeper()
	cleared, err := sweeper.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if cleared == 0 {
		t.Fatal("sweep cleared nothing after the buffer wrapped")
	}
	threshold := buffer.OverwrittenBefore()
	var remaining int
	for _, id := range ids {
		known, article := articlestest.Lookup(t, history.Store, id)
		if !known {
			t.Fatalf("%s lost its history", id)
		}
		if article == nil {
			continue
		}
		remaining++
		if article.Token.Position < threshold {
			t.Errorf("%s at %d is below the overwrite boundary %d but kept", id, article.Token.Position, threshold)
		}
		if available, err := buffer.Available(article.Token); err != nil || !available {
			t.Errorf("%s kept a reference to an unavailable body: %v", id, err)
		}
	}
	if remaining == 0 || int64(remaining)+cleared != int64(len(ids)) {
		t.Fatalf("sweep cleared %d and kept %d of %d references", cleared, remaining, len(ids))
	}
	if again, err := sweeper.Run(t.Context()); err != nil || again != 0 {
		t.Fatalf("second pass without new writes cleared %d: %v", again, err)
	}
}
