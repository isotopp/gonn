package tests

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gonn/internal/spool"
)

func TestReaderBrowseTransitArticles(t *testing.T) {
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	buffer := filepath.Join(site, "storage", "default.cycbuff")
	if err := os.Remove(buffer); err != nil {
		t.Fatal(err)
	}
	if err := spool.Create(buffer, 16<<10); err != nil {
		t.Fatal(err)
	}
	defer startControlTestDaemon(t, binary, site)()
	configureIHAVEPeer(t, binary, site)
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	for _, name := range []string{"local.reader", "local.private", "local.empty", "other.crosspost"} {
		control("operator", "group", "add", name)
	}
	upstream, feed := dialIHAVEPeer(t, binary, site)
	defer upstream.Close()
	post := func(id, groups, extra, body string) string {
		t.Helper()
		raw := ihaveArticle(id, groups, time.Now(), extra, body)
		offerArticle(t, upstream, feed, id, raw, 235)
		return raw
	}
	const first = "<first-reader@example.net>"
	const crosspost = "<crosspost-reader@example.net>"
	post("<private-reader@example.net>", "local.private", "", "private\r\n")
	post(first, "local.reader", "", "first\r\n")
	subject := strings.Repeat("complete ", 65) + "subject boundary"
	from := `"` + strings.Repeat("Full ", 110) + `From Boundary" <reader@example.net>`
	raw := ihaveArticle(crosspost, "local.reader,other.crosspost", time.Now(),
		"References: <first-reader@example.net>\r\n\t<parent@example.net>\r\nLines: 900\r\n", "one\r\ntwo\r\n")
	raw = replaceBrowseHeader(t, raw, "Subject", subject)
	raw = replaceBrowseHeader(t, raw, "From", from)
	offerArticle(t, upstream, feed, crosspost, raw, 235)

	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	control("user", "add", "reader-fixture", "--groups", "local.*,!local.private,other.crosspost", "--password-file", secret)
	control("operator", "config", "set", "reader.implicit-tls", "127.0.0.1:0")
	control("operator", "config", "set", "reader.enabled", "true")
	conn, read := connectReaderFixture(t, site, transitTestAddress(t, control("stats"), "reader implicit TLS"), false)
	defer conn.Close()
	capabilities := getTransitCapabilities(t, conn, read)
	for _, capability := range []string{"READER\r\n", "LIST ACTIVE NEWSGROUPS OVERVIEW.FMT\r\n", "OVER\r\n", "AUTHINFO USER\r\n"} {
		if !strings.Contains(capabilities, capability) {
			t.Fatalf("missing capability %q from %q", capability, capabilities)
		}
	}
	browseResponse(t, conn, read, "MODE READER", "201")
	browseResponse(t, conn, read, "LIST ACTIVE", "480")
	readerFixtureAuth(t, conn, read, "reader-fixture", "fixture-reader", 281)
	browseResponse(t, conn, read, "OVER", "412")
	browseResponse(t, conn, read, "GROUP local.private", "411")
	browseResponse(t, conn, read, "GROUP local.unknown", "411")
	checkBrowseLines(t, conn, read, "LIST", "215", "local.empty 0 1 y", "local.reader 2 1 y", "other.crosspost 1 1 y")
	checkBrowseLines(t, conn, read, "LIST ACTIVE *,!local.*,local.read?r", "215", "local.reader 2 1 y", "other.crosspost 1 1 y")
	checkBrowseLines(t, conn, read, "LIST ACTIVE local.private", "215")
	checkBrowseLines(t, conn, read, "LIST NEWSGROUPS local.*", "215")
	browseResponse(t, conn, read, "LIST ACTIVE local.*,,local.reader", "501")
	browseResponse(t, conn, read, "OVER <private-reader@example.net>", "503")
	checkBrowseLines(t, conn, read, "LIST OVERVIEW.FMT", "215", "Subject:", "From:", "Date:", "Message-ID:", "References:", ":bytes", ":lines")
	browseResponse(t, conn, read, "GROUP local.empty", "211 0 1 0 local.empty")
	browseResponse(t, conn, read, "OVER", "420")
	checkBrowseLines(t, conn, read, "LISTGROUP local.reader 2-", "211 2 1 2 local.reader", "2")
	browseResponse(t, conn, read, "GROUP local.private", "411")
	lines := browseLines(t, conn, read, "OVER 1-", "224")
	if len(lines) != 2 {
		t.Fatalf("overview = %q", lines)
	}
	firstFields, secondFields := strings.Split(lines[0], "\t"), strings.Split(lines[1], "\t")
	if len(firstFields) != 8 || firstFields[0] != "1" || firstFields[4] != first {
		t.Fatalf("first overview row = %q", lines[0])
	}
	if len(secondFields) != 8 || secondFields[0] != "2" || secondFields[1] != subject || secondFields[2] != from ||
		secondFields[4] != crosspost || secondFields[5] != first+" <parent@example.net>" ||
		secondFields[6] != strconv.Itoa(len(raw)) || secondFields[7] != "2" {
		t.Fatalf("crosspost overview = %q", secondFields)
	}
	checkBrowseLines(t, conn, read, "OVER", "224", lines[0])
	checkBrowseLines(t, conn, read, "XOVER 2", "224", lines[1])
	browseResponse(t, conn, read, "OVER 2-1", "423")
	browseResponse(t, conn, read, "OVER +1", "501")
	checkBrowseLines(t, conn, read, "LISTGROUP other.crosspost 2-1", "211 1 1 1 other.crosspost")
	checkBrowseLines(t, conn, read, "OVER", "224", "1"+lines[1][1:])
	control("user", "groups", "reader-fixture", "local.reader")
	browseResponse(t, conn, read, "OVER 1-", "412")
	checkBrowseLines(t, conn, read, "LIST ACTIVE", "215", "local.reader 2 1 y")
	browseResponse(t, conn, read, "GROUP local.private", "411")

	const wrapped = "<wrap-reader@example.net>"
	post(wrapped, "local.reader", "", strings.Repeat("w", 3600)+"\r\n")
	checkBrowseLines(t, conn, read, "LISTGROUP local.reader", "211 3 1 3 local.reader", "1", "2", "3")
	browseResponse(t, conn, read, "OVER 1-2", "423")
	control("operator", "expire")
	checkBrowseLines(t, conn, read, "LISTGROUP local.reader", "211 1 3 3 local.reader", "3")
	browseResponse(t, conn, read, "OVER 1-2", "423")
	post("<wrap-all-reader@example.net>", "local.private", "", strings.Repeat("z", 3600)+"\r\n")
	control("operator", "expire")
	checkBrowseLines(t, conn, read, "LISTGROUP local.reader", "211 0 4 3 local.reader")
	browseResponse(t, conn, read, "OVER", "420")
	control("operator", "group", "remove", "local.reader")
	browseResponse(t, conn, read, "OVER 3", "412")
	checkBrowseLines(t, conn, read, "LIST ACTIVE", "215")
}

func replaceBrowseHeader(t *testing.T, raw, name, value string) string {
	t.Helper()
	lines := strings.Split(raw, "\r\n")
	for i, line := range lines {
		if strings.HasPrefix(line, name+": ") {
			lines[i] = name + ": " + value
			return strings.Join(lines, "\r\n")
		}
	}
	t.Fatalf("missing header %q", name)
	return ""
}

func browseResponse(t *testing.T, conn net.Conn, read *bufio.Reader, command, want string) {
	t.Helper()
	if err := conn.SetDeadline(time.Now().Add(daemonWait(5 * time.Second))); err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(conn, "%s\r\n", command); err != nil {
		t.Fatal(err)
	}
	if line, err := read.ReadString('\n'); err != nil || !strings.HasSuffix(line, "\r\n") ||
		!strings.HasPrefix(line, want+" ") && line != want+"\r\n" {
		t.Fatalf("%s: response %q, %v; want %q", command, line, err, want)
	}
}

func browseLines(t *testing.T, conn net.Conn, read *bufio.Reader, command, status string) []string {
	t.Helper()
	browseResponse(t, conn, read, command, status)
	var lines []string
	for {
		line, err := read.ReadString('\n')
		if err != nil {
			t.Fatalf("%s: read multiline: %v", command, err)
		}
		if line == ".\r\n" {
			return lines
		}
		lines = append(lines, strings.TrimSuffix(line, "\r\n"))
	}
}

func checkBrowseLines(t *testing.T, conn net.Conn, read *bufio.Reader, command, status string, want ...string) {
	t.Helper()
	if got := browseLines(t, conn, read, command, status); !slices.Equal(got, want) {
		t.Fatalf("%s: lines %q; want %q", command, got, want)
	}
}
