package tests

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestPathIsUpdatedOnAcceptance checks the Path handling of RFC 5537
// section 3.2.1 end to end: an article accepted from a peer is stored with
// the site's identity and a Path diagnostic, the reader serves that Path
// and the downstream peer receives it unchanged; an article whose Path
// already names the site is refused on IHAVE and TAKETHIS and not stored;
// and a local post goes out with its injection Path, naming the site once.
func TestPathIsUpdatedOnAcceptance(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	downstream := newDownstreamFixture(t, false, nil)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	const identity = "relay.example.net"
	control("config", "set", "path-identity", identity)
	control("group", "add", "local.carried")
	feedSecret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(feedSecret, []byte("fixture-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// The peer is known in Path as source.example, ihaveArticle's leftmost
	// identity, not by its name.
	control("peer", "inbound", "set", "upstream", "feed-login", "--password-file", feedSecret, "--path-identity", "source.example")
	readerSecret := filepath.Join(t.TempDir(), "reader-password")
	if err := os.WriteFile(readerSecret, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	control("reader", "add", "reader-fixture", "--groups", "local.*", "--password-file", readerSecret)
	control("config", "set", "reader.implicit-tls", "127.0.0.1:0")
	control("config", "set", "reader.enabled", "true")
	setDownstream(t, binary, site, downstream.address, "--tls-ca", downstream.ca)
	subscribeDownstream(t, binary, site)

	conn, read := connectReaderFixture(t, site, transitTestAddress(t, control("stats"), "reader implicit TLS"), false)
	defer conn.Close()
	readerFixtureAuth(t, conn, read, "reader-fixture", "fixture-reader", 281)
	feed, feedReader := dialIHAVEPeer(t, binary, site)
	defer feed.Close()

	// "!!" when the leftmost identity is the peer's, ".MISMATCH." and the
	// peer's first identity when it is not.
	const match, mismatch = "<path-match@example.net>", "<path-mismatch@example.net>"
	matchRaw := ihaveArticle(match, "local.carried", time.Now(), "", "match\r\n")
	mismatchRaw := strings.Replace(ihaveArticle(mismatch, "local.carried", time.Now(), "", "mismatch\r\n"),
		"Path: source.example!", "Path: other.example!", 1)
	for _, transfer := range []struct{ id, raw, prefix, path string }{
		{match, matchRaw, identity + "!!", identity + "!!source.example!!other.example!.POSTED!not-for-mail"},
		{mismatch, mismatchRaw, identity + "!.MISMATCH.source.example!",
			identity + "!.MISMATCH.source.example!other.example!!other.example!.POSTED!not-for-mail"},
	} {
		offerArticle(t, feed, feedReader, transfer.id, transfer.raw, 235)
		head := browseLines(t, conn, read, "HEAD "+transfer.id, "221")
		if !slices.Contains(head, "Path: "+transfer.path) {
			t.Fatalf("reader HEAD %s = %q, want Path %q", transfer.id, head, transfer.path)
		}
		delivered := downstream.receive(t)
		// The downstream peer gets the stored bytes: the Path the reader
		// serves, and nothing else changed.
		want := strings.Replace(transfer.raw, "Path: ", "Path: "+transfer.prefix, 1)
		if delivered.kind != "article" || delivered.id != transfer.id || string(delivered.raw) != want {
			t.Fatalf("downstream received %+v, want %s as %q", delivered, transfer.id, want)
		}
	}

	// An article that names the site, in any case and anywhere but the
	// tail, is refused on both commands and not stored. It has been here,
	// so it is not wanted again.
	const looped, streamed = "<path-loop@example.net>", "<path-loop-streamed@example.net>"
	naming := func(id, path string) string {
		return strings.Replace(ihaveArticle(id, "local.carried", time.Now(), "", "loop\r\n"),
			"Path: source.example!!", "Path: "+path, 1)
	}
	offerArticle(t, feed, feedReader, looped, naming(looped, "source.example!!RELAY.example.net!"), 437)
	writeStreamingTestCommands(t, feed, streamingTestArticle(streamed, naming(streamed, identity+"!!source.example!!")))
	expectStreamingResponse(t, feedReader, 439, streamed)
	for _, id := range []string{looped, streamed} {
		browseResponse(t, conn, read, "STAT "+id, "430")
		writeStreamingTestCommands(t, feed, "CHECK "+id+"\r\n")
		expectStreamingResponse(t, feedReader, 438, id)
	}

	// A local post carries the site from injection; it is sent with the
	// site named once.
	const posted = "<path-post@example.net>"
	browseResponse(t, conn, read, "POST", "340")
	sendIHAVEBody(t, conn, read, "From: Reader <reader@example.net>\r\nNewsgroups: local.carried\r\n"+
		"Subject: Post\r\nMessage-ID: "+posted+"\r\n\r\nposted\r\n", 240)
	delivered := downstream.receive(t)
	path := headerLine(string(delivered.raw), "Path")
	host := postedPathHost(t, strings.TrimPrefix(headerLine(string(delivered.raw), "Injection-Info"), "Injection-Info: "), "127.0.0.1")
	if delivered.kind != "article" || delivered.id != posted ||
		path != "Path: "+identity+"!.POSTED."+host+"!not-for-mail" || strings.Count(path, identity) != 1 {
		t.Fatalf("downstream received the post %+v with %q, want the injection Path naming the site once", delivered, path)
	}
	waitDownstreamQueueEmpty(t, site)
	select {
	case extra := <-downstream.events:
		t.Fatalf("downstream received a refused article: %+v", extra)
	default:
	}
}

// headerLine returns the first header line of raw with the given name.
func headerLine(raw, name string) string {
	head, _, _ := strings.Cut(raw, "\r\n\r\n")
	for line := range strings.SplitSeq(head, "\r\n") {
		if field, _, ok := strings.Cut(line, ":"); ok && strings.EqualFold(field, name) {
			return line
		}
	}
	return ""
}
