package tests

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gonn/internal/metadata"
)

// A site gets the group junk without a restart. What is in it is not offered to
// a peer that subscribes to everything and to junk by name.
func TestJunkIsSwitchedOnAndNotRelayed(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	fixture := newDownstreamFixture(t, false, nil)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	setDownstream(t, binary, site, fixture.address, "--tls-ca", fixture.ca)
	for _, list := range []string{"limit", "request"} {
		runSubscriptionCLI(t, binary, site, true, list, "down", "*,junk,alt.unknown")
	}
	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	offer := func(id, newsgroups string, code int) {
		t.Helper()
		offerArticle(t, in, reader, id, ihaveArticle(id, newsgroups, time.Now(), "", "fixture\r\n"), code)
	}

	offer("<off@example.net>", "alt.unknown", 437)
	if out := controlTestCommand(t, binary, site, false, "config", "set", "articles.junk", "true"); !strings.Contains(out, "no metabuf junk") {
		t.Errorf("junk without a buffer: %s", out)
	}
	controlTestCommand(t, binary, site, true, "storage", "buffer", "add", "junk", "--size", "1MiB")
	controlTestCommand(t, binary, site, true, "storage", "sync")
	offer("<still-off@example.net>", "alt.unknown", 437)
	controlTestCommand(t, binary, site, true, "config", "set", "articles.junk", "true")
	offer("<unknown@example.net>", "alt.unknown", 235)
	offer("<junk@example.net>", "junk", 235)
	controlTestCommand(t, binary, site, true, "group", "add", "alt.unknown")
	offer("<created@example.net>", "alt.unknown", 235)
	// The peer gets the articles in order, so nothing went before this one.
	if event := fixture.receive(t); event.kind != "article" || event.id != "<created@example.net>" {
		t.Errorf("the peer got %s %s, %v", event.kind, event.id, event.err)
	}
	waitDownstreamQueueEmpty(t, site)
	if stats := controlTestCommand(t, binary, site, true, "stats"); !strings.Contains(stats, "\narticles junk: 2\n") || !strings.Contains(stats, "articles accepted: 1\n") {
		t.Errorf("stats:\n%s", stats)
	}
	controlTestCommand(t, binary, site, true, "config", "set", "articles.junk", "false")
	offer("<off-again@example.net>", "sci.unknown", 437)
}

// What gonn counted for unknown groups is there after a restart, although the
// table is written only once a minute.
func TestUnknownGroupsAreCountedOverARestart(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	for round := range 2 {
		stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
		t.Cleanup(stop)
		if round == 0 {
			configureIHAVEPeer(t, binary, site)
		}
		in, reader := dialIHAVEPeer(t, binary, site)
		defer in.Close()
		for i := range 2 {
			id := fmt.Sprintf("<%d.%d@example.net>", round, i)
			offerArticle(t, in, reader, id, ihaveArticle(id, "alt.unknown", time.Now(), "", "fixture\r\n"), 437)
		}
		stop()
	}
	store, err := metadata.Open(t.Context(), filepath.Join(site, "storage", metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	list, err := store.UnknownGroups(t.Context())
	if err != nil || len(list) != 1 || list[0].Name != "alt.unknown" || list[0].Articles != 4 || len(list[0].Authors) != 1 || list[0].MessageID != "<1.1@example.net>" {
		t.Errorf("stored %+v, %v", list, err)
	}
}
