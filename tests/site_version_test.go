package tests

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/site"
)

// site.yaml has a format version, and gonn serve migrates a version 1
// file, which had listeners for transit and for readers, to version 2 with
// one NNTP listener pair (US-07 of the one-nntp-listener epic).

// version1Site turns the site.yaml of the stopped site, as
// initControlTestSite leaves it, into a version 1 file with all four
// listener keys: transit's implicit-TLS address differs from the reader's,
// which wins, and transit's STARTTLS address is the only one set. It
// returns the file.
func version1Site(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, site.File)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	v1 := string(data)
	for _, edit := range [][2]string{
		{"version: 3\n", ""},
		{"nntp:\n  enabled: true\n  implicit-tls: 127.0.0.1:0\n  starttls: 127.0.0.1:0\n",
			"# The peers.\ntransit:\n  enabled: true\n  implicit-tls: '[::1]:0'\n  starttls: 127.0.0.1:0\n"},
		{"reader:\n  enabled: false\n", "reader:\n  enabled: false\n  implicit-tls: 127.0.0.1:0\n  starttls: \"\"\n"},
	} {
		if !strings.Contains(v1, edit[0]) {
			t.Fatalf("site.yaml lacks %q:\n%s", edit[0], v1)
		}
		v1 = strings.Replace(v1, edit[0], edit[1], 1)
	}
	v1 += "concurrency:\n  max-sessions: 20\n"
	if err := os.WriteFile(path, []byte(v1), 0600); err != nil {
		t.Fatal(err)
	}
	return v1
}

// checkVersion2 checks that site.yaml in dir is the migration of a file
// made by version1Site, and that site.yaml.v1 holds v1.
func checkVersion2(t *testing.T, dir, v1 string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, site.File))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.HasPrefix(text, "version: 3\n") || strings.Contains(text, "transit") || strings.Contains(text, "[::1]") ||
		!strings.Contains(text, "# The peers.\nnntp:\n  enabled: true\n  implicit-tls: 127.0.0.1:0\n  starttls: 127.0.0.1:0\n") ||
		!strings.Contains(text, "max-sessions: 40") {
		t.Errorf("site.yaml after the migration:\n%s", text)
	}
	saved, err := os.ReadFile(filepath.Join(dir, site.File+".v1"))
	if err != nil || string(saved) != v1 {
		t.Errorf("site.yaml.v1 holds %v\n%s\nwant\n%s", err, saved, v1)
	}
}

// gonn serve starts on a version 1 site.yaml with four listener keys,
// comes up on two NNTP listeners at the addresses the migration chose,
// writes the version 2 file, keeps the original as site.yaml.v1, and logs
// each change. A reload of a version 1 file reads it as migrated and
// writes nothing; config set then migrates and writes it.
func TestServeMigratesAVersion1Site(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	dir := shortControlTestDir(t)
	initControlTestSite(t, binary, dir)
	v1 := version1Site(t, dir)

	var log bytes.Buffer
	process, stopped := startLoggedControlTestProcess(t, binary, dir, &log)
	stats := controlTestCommand(t, binary, dir, true, "stats")
	for _, label := range []string{"NNTP implicit TLS", "NNTP STARTTLS"} {
		// The reader's implicit-TLS address won over transit's [::1].
		if host, _, _ := net.SplitHostPort(transitTestAddress(t, stats, label)); host != "127.0.0.1" {
			t.Errorf("%s is on %s; want 127.0.0.1", label, host)
		}
	}
	checkVersion2(t, dir, v1)

	// A reload reads a version 1 file as migrated and leaves it alone.
	path := filepath.Join(dir, site.File)
	backup := path + ".v1"
	if err := os.Remove(backup); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(v1), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, dir, true, "reload")
	show := controlTestCommand(t, binary, dir, true, "config", "show")
	if !strings.HasPrefix(show, "version: 3\n") || !strings.Contains(show, "nntp:\n  enabled: true\n  implicit-tls: 127.0.0.1:0\n  starttls: 127.0.0.1:0\n") || strings.Contains(show, "[::1]") {
		t.Errorf("config show after a reload of a version 1 file:\n%s", show)
	}
	if data, _ := os.ReadFile(path); string(data) != v1 {
		t.Errorf("the reload rewrote site.yaml:\n%s", data)
	}
	if _, err := os.Lstat(backup); err == nil {
		t.Error("the reload made site.yaml.v1")
	}

	// config set migrates the file before it saves the setting.
	controlTestCommand(t, binary, dir, true, "config", "set", "mail-complaints-to", "abuse@example.net")
	checkVersion2(t, dir, v1)
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), "mail-complaints-to: abuse@example.net") {
		t.Errorf("config set did not save its setting:\n%s", data)
	}

	stopControlTestProcess(t, process, stopped)
	for _, change := range []string{
		"transit.implicit-tls [::1]:0 is no longer used",
		"nntp.starttls: 127.0.0.1:0, from transit.starttls",
		"concurrency.max-sessions: 40, twice 20",
		"site.yaml.v1",
	} {
		if strings.Count(log.String(), change) != 2 {
			t.Errorf("the log does not name %q at the start and at config set:\n%s", change, log.String())
		}
	}
}

// A variable of a removed listener key stops the start and names the
// variable that replaces it, and site.yaml is left as it was.
func TestServeRefusesARemovedVariable(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	dir := shortControlTestDir(t)
	initControlTestSite(t, binary, dir)
	v1 := version1Site(t, dir)
	setDaemonEnv(t, "GONN_READER_IMPLICIT_TLS", "127.0.0.1:0")
	if output := serveFails(t, binary, dir); !strings.Contains(output, "GONN_READER_IMPLICIT_TLS") || !strings.Contains(output, "GONN_NNTP_IMPLICIT_TLS") {
		t.Errorf("serve with GONN_READER_IMPLICIT_TLS set:\n%s\nwant it refused, naming GONN_NNTP_IMPLICIT_TLS", output)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, site.File)); string(data) != v1 {
		t.Errorf("the refused start changed site.yaml:\n%s", data)
	}
}
