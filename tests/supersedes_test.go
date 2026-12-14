package tests

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestSupersedesFilesIndependentlyOfLocalWithdrawal(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	fixture := newDownstreamFixture(t, false, nil)
	defer startControlTestDaemon(t, binary, site)()
	configureIHAVEPeer(t, binary, site)
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	control("operator", "group", "add", "local.carried")
	control("storage", "rule", "set", "history-only", "--groups", "local.trash", "--to", "trash")
	control("storage", "sync")
	setDownstream(t, binary, site, "127.0.0.1:1", "--tls-ca", fixture.ca)
	subscribeDownstream(t, binary, site)

	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	control("user", "add", "reader-fixture", "--groups", "local.*", "--password-file", secret)
	control("operator", "config", "set", "reader.implicit-tls", "127.0.0.1:0")
	control("operator", "config", "set", "reader.enabled", "true")
	nnrp, reader := connectReaderFixture(t, site, transitTestAddress(t, control("stats"), "reader implicit TLS"), false)
	defer nnrp.Close()
	readerFixtureAuth(t, nnrp, reader, "reader-fixture", "fixture-reader", 281)

	in, feed := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	raw := func(id, groups, headers string) string {
		return ihaveArticle(id, groups, time.Now(), headers, "supersedes fixture\r\n")
	}
	send := func(id, headers string) {
		t.Helper()
		offerArticle(t, in, feed, id, raw(id, "local.carried", headers), 235)
	}
	stat := func(id, status string) {
		t.Helper()
		browseResponse(t, nnrp, reader, "STAT "+id, status)
	}

	const early = "<early-replacement@example.net>"
	const late = "<later-original@example.net>"
	send(early, "Supersedes: "+late+"\r\n")
	stat(early, "223 0 "+early)
	send(late, "")
	stat(late, "223 0 "+late)

	const historyOnly = "<history-only-original@example.net>"
	const replacesHistoryOnly = "<replaces-history-only@example.net>"
	offerArticle(t, in, feed, historyOnly, raw(historyOnly, "local.carried,local.trash", ""), 235)
	stat(historyOnly, "430")
	sendNNTPCommand(t, in, feed, "IHAVE "+historyOnly, 435)
	send(replacesHistoryOnly, "Supersedes: "+historyOnly+"\r\n")
	stat(replacesHistoryOnly, "223 0 "+replacesHistoryOnly)

	const locked = "<locked-original@example.net>"
	const unmatched = "<unmatched-replacement@example.net>"
	const matched = "<matched-replacement@example.net>"
	const targetLock = "Cancel-Lock: sha256:s/pmK/3grrz++29ce2/mQydzJuc7iqHn1nqcJiQTPMc=\r\n"
	const key = "Cancel-Key: sha256:qv1VXHYiCGjkX/N1nhfYKcAeUn8bCVhrWhoKuBSnpMA=\r\n"
	send(locked, targetLock)
	writeStreamingTestCommands(t, in, streamingTestArticle(unmatched, raw(unmatched, "local.carried",
		"Supersedes: "+locked+"\r\nCancel-Key: sha256:d3Jvbmc=\r\n")))
	expectStreamingResponse(t, feed, 239, unmatched)
	stat(unmatched, "223 0 "+unmatched)
	stat(locked, "223 0 "+locked)

	const rejected = "<rejected-replacement@example.net>"
	offerArticle(t, in, feed, rejected, raw(rejected, "local.uncarried", "Supersedes: "+locked+"\r\n"+key), 437)
	stat(rejected, "430")
	stat(locked, "223 0 "+locked)
	send(matched, "Supersedes: "+locked+"\r\n"+key)
	stat(matched, "223 0 "+matched)
	stat(locked, "430")

	setDownstream(t, binary, site, fixture.address)
	want := []string{early, late, replacesHistoryOnly, unmatched, matched}
	var got []string
	for range want {
		event := fixture.receive(t)
		if event.kind != "article" {
			t.Fatalf("unexpected downstream result: %+v", event)
		}
		got = append(got, event.id)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("downstream articles = %v; want %v", got, want)
	}
	waitDownstreamQueueEmpty(t, site)
}
