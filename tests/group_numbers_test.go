package tests

import (
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"gonn/internal/metadata"
)

func TestTransitGroupNumbersSurviveDaemonRestartAndExpiry(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	for _, group := range []string{"local.one", "local.two", "local.expiring"} {
		controlTestCommand(t, binary, site, true, "operator", "group", "add", group)
	}
	controlTestCommand(t, binary, site, true, "operator", "config", "set", "articles.history-window", "2400h")

	now := time.Now()
	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()
	const first = "<first-in-one@example.net>"
	const expiring = "<will-expire@example.net>"
	const crosspost = "<in-both-groups@example.net>"
	offerArticle(t, conn, reader, first, ihaveArticle(first, "local.one,local.unfiled", now, "", "first article\r\n"), 235)
	offerArticle(t, conn, reader, expiring, ihaveArticle(expiring, "local.one,local.expiring", now.Add(-91*24*time.Hour), "", "middle article\r\n"), 235)
	offerArticle(t, conn, reader, crosspost, ihaveArticle(crosspost, "local.one,local.two", now, "", "crosspost\r\n"), 235)

	db, err := metadata.Open(t.Context(), filepath.Join(site, "storage", "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	check := func(group string, want ...metadata.GroupArticle) {
		t.Helper()
		got, err := db.GroupArticles(t.Context(), group, 1, 20, 20)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("group %s articles = %v, %v, want %v", group, got, err, want)
		}
	}
	firstInOne := metadata.GroupArticle{Number: 1, MessageID: first}
	crosspostInOne := metadata.GroupArticle{Number: 3, MessageID: crosspost}
	crosspostInTwo := metadata.GroupArticle{Number: 1, MessageID: crosspost}
	check("local.one", firstInOne, metadata.GroupArticle{Number: 2, MessageID: expiring}, crosspostInOne)
	check("local.two", crosspostInTwo)
	check("local.expiring", metadata.GroupArticle{Number: 1, MessageID: expiring})
	check("local.unfiled")

	controlTestCommand(t, binary, site, true, "storage", "buffer", "add", "replacement", "--size", "64KiB")
	controlTestCommand(t, binary, site, true, "storage", "rule", "set", "default", "--groups", "*", "--to", "replacement")
	controlTestCommand(t, binary, site, true, "storage", "sync")
	controlTestCommand(t, binary, site, true, "storage", "buffer", "retire", "default")
	controlTestCommand(t, binary, site, true, "operator", "config", "set", "articles.history-window", "2160h")
	conn.Close()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	stop()

	t.Cleanup(startControlTestDaemon(t, binary, site))
	db, err = metadata.Open(t.Context(), filepath.Join(site, "storage", "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	check("local.one", firstInOne, metadata.GroupArticle{Number: 2, MessageID: expiring}, crosspostInOne)
	check("local.two", crosspostInTwo)
	controlTestCommand(t, binary, site, true, "operator", "expire")
	check("local.one", firstInOne, crosspostInOne)
	check("local.two", crosspostInTwo)
	check("local.expiring")

	afterRestart, reader := dialIHAVEPeer(t, binary, site)
	defer afterRestart.Close()
	const next = "<new-after-expiry@example.net>"
	offerArticle(t, afterRestart, reader, next, ihaveArticle(next, "local.one,local.two,local.expiring", now, "", "new article\r\n"), 235)
	check("local.one", firstInOne, crosspostInOne, metadata.GroupArticle{Number: 4, MessageID: next})
	check("local.two", crosspostInTwo, metadata.GroupArticle{Number: 2, MessageID: next})
	check("local.expiring", metadata.GroupArticle{Number: 2, MessageID: next})

	page, err := db.GroupArticles(t.Context(), "local.one", 2, 4, 1)
	if err != nil || !slices.Equal(page, []metadata.GroupArticle{crosspostInOne}) {
		t.Fatalf("group range spanning an expiry gap = %v, %v", page, err)
	}
}
