package tests

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/metrichistory"
	"github.com/isotopp/gonn/internal/site"
)

// The daemon has the history of metrics open while web.enabled and web.peers are on,
// and follows config set and a reload. What it keeps is tested in
// internal/metrichistory. SQLite deletes its log when the file is closed, so the log
// tells whether it is open.
func TestTheHistoryOfMetricsFollowsTheSettings(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	dir := shortControlTestDir(t)
	initControlTestSite(t, binary, dir)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, dir))
	t.Cleanup(stop)
	file := filepath.Join(dir, "storage", metrichistory.Filename)
	exists := func(path string) bool {
		t.Helper()
		_, err := os.Stat(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		return err == nil
	}
	waitOpen := func(when string, want bool) {
		t.Helper()
		for deadline := time.Now().Add(daemonGuard()); exists(file+"-wal") != want; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: the history is open: %v, want %v", when, !want, want)
			}
		}
	}
	set := func(name, value string) {
		t.Helper()
		controlTestCommand(t, binary, dir, true, "config", "set", name, value)
	}

	set("web.address", "127.0.0.1:0")
	if exists(file) {
		t.Fatal("there is a history without the web port")
	}
	set("web.enabled", "true")
	waitOpen("web.enabled on", true)
	set("web.peers", "false")
	waitOpen("web.peers off", false)
	if !exists(file) {
		t.Fatal("the file is gone with the setting")
	}
	editSiteConfig(t, dir, func(cfg *site.Config) { cfg.Web.Peers = true })
	controlTestCommand(t, binary, dir, true, "reload")
	waitOpen("web.peers on after a reload", true)
	stop()
	waitOpen("gonn stopped", false)
}
