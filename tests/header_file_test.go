package tests

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/headerfile"
	"github.com/isotopp/gonn/internal/management"
)

// The daemon keeps a header file of all articles in storage/headers, beside
// filing. What the follower does in detail is tested in internal/headerfollow;
// these tests show that the daemon runs it on the real stores.

// headerFileArticles are enough to fill a block of the file. What is not in a
// full block yet is only in memory.
const headerFileArticles = 5000

// stream files articles on one connection, without waiting for each reply.
func (s *syncRoundSite) stream(prefix string, count int) {
	s.t.Helper()
	conn, reader := dialIHAVEPeer(s.t, s.binary, s.site)
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(daemonGuard())); err != nil {
		s.t.Fatal(err)
	}
	writeStreamingTestCommands(s.t, conn, "MODE STREAM\r\n")
	expectNNTPResponse(s.t, reader, 203)
	go func() {
		out := bufio.NewWriter(conn)
		for i := range count {
			id := fmt.Sprintf("<%s-%d@example.net>", prefix, i)
			raw := strings.Replace(ihaveArticle(id, "local.carried", time.Now(), "", "short\r\n"), "Subject: Fixture", "Subject: "+prefix, 1)
			_, _ = out.WriteString(streamingTestArticle(id, raw))
		}
		_ = out.Flush()
	}()
	for range count {
		if line, err := reader.ReadString('\n'); err != nil || !strings.HasPrefix(line, "239 ") {
			s.t.Fatalf("an article got %q, %v", line, err)
		}
	}
}

func (s *syncRoundSite) headerDir() string { return filepath.Join(s.site, "storage", "headers") }

// headerRows searches a copy of the header file, since only one process may have
// it open. It returns how many articles have a subject.
func (s *syncRoundSite) headerRows(subject string) int {
	s.t.Helper()
	dir := filepath.Join(s.t.TempDir(), "headers")
	if err := os.CopyFS(dir, os.DirFS(s.headerDir())); err != nil {
		s.t.Fatal(err)
	}
	file, err := headerfile.Open(dir, headerfile.Options{})
	if err != nil {
		s.t.Fatal(err)
	}
	defer file.Close()
	hits, err := file.Search(s.t.Context(), headerfile.Query{
		Subject: []string{subject}, Author: []string{"poster@example.net"},
		Group: func(name []byte) bool { return string(name) == "local.carried" }, Limit: 1 << 20,
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return len(hits)
}

func (s *syncRoundSite) waitHeaderRows(subject string) {
	s.t.Helper()
	waitUntil(s.t, "articles with the subject "+subject+" in the header file", func() (bool, any) {
		if _, err := os.Stat(s.headerDir()); err != nil {
			return false, err
		}
		rows := s.headerRows(subject)
		return rows > 0, rows
	})
}

// waitHeaderFile waits until the file is complete, and checks its size.
func (s *syncRoundSite) waitHeaderFile(rows int) {
	s.t.Helper()
	want := fmt.Sprintf(" rows=%d ", rows)
	if line := waitLogLines(s.t, s.log, "the header file is complete")[0]; !strings.Contains(line, want) {
		s.t.Fatalf("want%s, got %s", want, line)
	}
}

func TestTheHeaderFileFollowsTheArticleStore(t *testing.T) {
	t.Parallel()
	s := newSyncRoundSite(t)
	s.waitHeaderFile(0)
	s.stream("first", headerFileArticles)
	s.waitHeaderRows("first")
	info, err := os.Stat(s.headerDir())
	if err != nil || info.Mode() != fs.ModeDir|0o700 {
		t.Fatalf("the directory is %v, %v; want mode 0700", info, err)
	}

	// A start goes on where the file ends, also after a kill.
	for _, end := range []func(){s.stop, func() { killDaemon(t, s.process, s.stopped); s.process = nil }} {
		end()
		s.start()
		s.waitHeaderFile(headerFileArticles)
		if line := matchingLines(s.log, "the header file is complete")[0]; strings.Contains(line, fmt.Sprintf(" added=%d ", headerFileArticles)) {
			t.Fatalf("the start began with an empty file: %s", line)
		}
	}

	// Without the directory it begins again.
	s.stop()
	if err := os.RemoveAll(s.headerDir()); err != nil {
		t.Fatal(err)
	}
	s.start()
	s.waitHeaderFile(headerFileArticles)

	// Switched off, the file is gone, also after a start, and switched on it is
	// complete.
	s.control("search", "disable")
	gone := func() {
		waitUntil(t, "the header file to be deleted", func() (bool, any) {
			_, err := os.Stat(s.headerDir())
			return errors.Is(err, fs.ErrNotExist), err
		})
	}
	gone()
	if status := s.waitSearch("off"); status.Enabled || status.Rows != 0 || status.LagSeconds != nil {
		t.Fatalf("switched off, the status is %+v", status)
	}
	if output := controlTestCommand(t, s.binary, s.site, false, "search", "rebuild"); !strings.Contains(output, "search is off") {
		t.Fatalf("a rebuild without a file: %s", output)
	}
	s.stop()
	if err := os.Mkdir(s.headerDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	s.start()
	gone()
	path := filepath.Join(s.site, "site.yaml")
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(text), "search:\n  enabled: false", "search:\n  enabled: true", 1)
	if changed == string(text) {
		t.Fatalf("search.enabled is not in site.yaml:\n%s", text)
	}
	if err := os.WriteFile(path, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	s.control("reload")
	s.waitHeaderFile(headerFileArticles)

	// A rebuild makes a new file with the same articles.
	s.control("search", "rebuild")
	waitLogLines(t, s.log, "the header file is made again, as asked")
	if line := waitLogLines(t, s.log, "the new header file is complete")[0]; !strings.Contains(line, fmt.Sprintf(" rows=%d ", headerFileArticles)) {
		t.Fatalf("the new file lacks articles: %s", line)
	}
	waitUntil(t, "the old file to be deleted", func() (bool, any) {
		files, err := filepath.Glob(s.headerDir() + "*")
		return err == nil && len(files) == 1, files
	})
	if status := s.waitSearch("following"); !status.Enabled || !status.Complete || status.Rows != headerFileArticles ||
		status.SizeBytes == 0 || status.LagSeconds == nil || *status.LagSeconds != 0 || status.Rebuild != nil {
		t.Fatalf("after the rebuild the status is %+v", status)
	}
	s.control("config", "set", "metrics.address", "127.0.0.1:0")
	s.control("config", "set", "metrics.enabled", "true")
	metrics := httpGet(t, "http://"+transitTestAddress(t, s.control("stats"), "metrics HTTP")+"/metrics")
	for _, want := range []string{`gonn_search_state{state="following"} 1`, fmt.Sprintf("gonn_search_rows %d", headerFileArticles), "gonn_search_lag_seconds 0"} {
		if !strings.Contains(metrics, "\n"+want+"\n") {
			t.Errorf("the metrics lack %q", want)
		}
	}
	s.control("search", "disable", "--yes")
	gone()
	s.control("search", "enable")
	waitLogged(t, s.log, "the header file is complete", 2)
}

// waitSearch waits until gonn search status shows a state, and returns the status.
func (s *syncRoundSite) waitSearch(state string) (status management.SearchStatus) {
	s.t.Helper()
	waitUntil(s.t, "the header file to be "+state, func() (bool, any) {
		status = management.SearchStatus{}
		if err := json.Unmarshal([]byte(s.control("search", "status", "--output", "json")), &status); err != nil {
			s.t.Fatal(err)
		}
		return status.State == state, status
	})
	return status
}

// Nothing that is wrong with the file keeps gonn from starting or filing.
func TestABrokenHeaderFileStopsNothing(t *testing.T) {
	t.Parallel()
	s := newSyncRoundSite(t)
	s.waitHeaderFile(0)
	s.stop()
	if err := os.RemoveAll(s.headerDir()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.headerDir(), nil, 0o600); err != nil { // Not a directory.
		t.Fatal(err)
	}
	s.start()
	waitLogLines(t, s.log, "the header file cannot be written")
	s.feed("beside", 3, 0, 0, "filed\r\n")
	if state := statsLine(t, s.control("stats"), "admission"); state != "running" {
		t.Fatalf("the admission state is %s", state)
	}
}

// The first file must not take the space that gonn needs to take articles.
func TestTheFirstHeaderFileNeedsRoom(t *testing.T) {
	t.Parallel()
	s := newAdmissionSite(t)
	s.control("search", "disable")
	s.stream("before", headerFileArticles)
	setFaults(t, s.site, "space articles 1074790400") // 1 MiB above GONN_MIN_FREE.
	s.waitRounds(3)
	s.control("search", "enable")
	status := s.waitSearch("paused")
	if !strings.Contains(status.Reason, "there is no room for the header file: it needs 2 MiB, and gonn can write 1 MiB") ||
		status.Complete || status.Rows != 0 || status.SizeBytes != 0 {
		t.Fatalf("without room the status is %+v", status)
	}
	s.waitRounds(3)
	expectAdmission(t, s, "running")
	s.stream("beside", 10)
	setFaults(t, s.site, "space articles "+plentySpace)
	if status := s.waitSearch("following"); !status.Complete || status.Rows < headerFileArticles+10 {
		t.Fatalf("with room the status is %+v", status)
	}
	expectAdmission(t, s, "running")
}

func TestTheHeaderFileWaitsWhileSpaceIsLow(t *testing.T) {
	t.Parallel()
	s := newAdmissionSite(t)
	s.waitHeaderFile(0)
	setFaults(t, s.site, "space articles "+lowSpace)
	waitLogLines(t, s.log, "the header file waits for space")
	setFaults(t, s.site, "space articles "+plentySpace)
	waitLogLines(t, s.log, "the header file goes on")

	// Enough to take articles, but not for a second file as well.
	setFaults(t, s.site, "space articles 1100000000")
	waitUntil(t, "a rebuild to be refused", func() (bool, any) {
		output := controlTestCommand(t, s.binary, s.site, false, "search", "rebuild")
		return strings.Contains(output, "there is no room for a second header file: it needs 128 MiB") && strings.Contains(output, "gonn search disable"), output
	})
	if state := statsLine(t, s.control("stats"), "admission"); state != "running" {
		t.Fatalf("the admission state is %s", state)
	}
}
