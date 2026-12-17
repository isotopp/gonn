package publicdocs

import (
	"reflect"
	"testing"
	"testing/fstest"
)

// scan scans one file, dir/page.md, with the given text.
func scan(t *testing.T, text string, exceptions ...string) []Finding {
	t.Helper()
	allowed := map[string]string{}
	for _, exception := range exceptions {
		allowed[exception] = "for the test"
	}
	findings, err := Scan(fstest.MapFS{"dir/page.md": {Data: []byte(text)}}, allowed)
	if err != nil {
		t.Fatal(err)
	}
	return findings
}

func TestScanFindsAPrivateKeyWithFileAndLine(t *testing.T) {
	t.Parallel()
	// Put together here, so that the source has no line that looks like a key.
	for _, kind := range []string{"", "RSA ", "EC ", "ENCRYPTED ", "OPENSSH "} {
		got := scan(t, "# Title\n\n    -----BEGIN "+kind+"PRIVATE"+" KEY-----\n")
		want := []Finding{{File: "dir/page.md", Line: 3, Kind: PrivateKey}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q: findings = %v; want %v", kind, got, want)
		}
	}
	if got := scan(t, "-----BEGIN CERTIFICATE-----\n"); got != nil {
		t.Errorf("a certificate was found: %v", got)
	}
}

func TestScanFindsACompleteVerifierButNotAShortenedOne(t *testing.T) {
	t.Parallel()
	prefix := "verifier: $argon2id$v=19$m=65536,t=3,p=1$"
	got := scan(t, "users:\n  "+prefix+"c2FsdA$aGFzaA\n")
	want := []Finding{{File: "dir/page.md", Line: 2, Kind: Verifier}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("findings = %v; want %v", got, want)
	}
	for _, short := range []string{prefix + "...", prefix + "<salt>$<hash>"} {
		if got := scan(t, short); got != nil {
			t.Errorf("%s: findings = %v", short, got)
		}
	}
}

// Every line has one mail address, host name or IP address that could be
// somebody's, and the text of the finding.
func TestScanFindsRealNamesAndAddresses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		line string
		kind Kind
		text string
	}{
		{"Write to <jo.doe+news@corp.test.de>.", MailAddress, "jo.doe+news@corp.test.de"},
		{"*:%s@lists.planted.org", MailAddress, "%s@lists.planted.org"},
		{"GET /articles/%3Ca%40planted.org%3E", MailAddress, "%3Ca%40planted.org"},
		// A mail domain and the host of a URL count with any ending.
		{"root@box.planted.lan", MailAddress, "root@box.planted.lan"},
		{"see https://wiki.planted.corp:8443/page", HostName, "wiki.planted.corp"},
		{"ftp://user:word@files.planted.sh/x", HostName, "files.planted.sh"},
		{"connect = news.planted.de:563", HostName, "news.planted.de"},
		{"or news.planted.farm, as a word", HostName, "news.planted.farm"},
		{"News.Planted.ORG.", HostName, "News.Planted.ORG"},
		{"/etc/ssl/news.planted.net/key.pem", HostName, "news.planted.net"},
		{"cert = /etc/ssl/news.planted.net.pem", HostName, "news.planted.net"},
		{"a name that only ends alike: badexample.com", HostName, "badexample.com"},
		{"addr=8.8.4.4", IPAddress, "8.8.4.4"},
		{"https://8.8.4.4:563/", IPAddress, "8.8.4.4"},
		{"addr=2a01:4f8::7 user=x", IPAddress, "2a01:4f8::7"},
		{"[2a01:4f8:0:1:2:3:4:5]:563", IPAddress, "2a01:4f8:0:1:2:3:4:5"},
		{"https://[2a01:4f8::7]:8443/", IPAddress, "2a01:4f8::7"},
		{"It is 2a01:4f8::7.", IPAddress, "2a01:4f8::7"},
		{"::ffff:8.8.4.4", IPAddress, "::ffff:8.8.4.4"},
	}
	for _, tt := range tests {
		got := scan(t, "\n"+tt.line+"\n")
		want := []Finding{{File: "dir/page.md", Line: 2, Kind: tt.kind, Text: tt.text}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: findings = %v; want %v", tt.line, got, want)
		}
	}
	if got := scan(t, "a.planted.de b.planted.de 8.8.4.4"); len(got) != 3 {
		t.Errorf("three on one line: findings = %v", got)
	}
}

func TestScanAllowsReservedAndPrivateNames(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"<a1@example.net> jo@news.example.com %3Ca%2Fb%40example.org%3E a@b.example x@y.invalid",
		"https://news.example.net:8443/peers/ http://localhost:80/ https://<host>:<port>/x http://app.localhost",
		"news.example.net!!upstream.example!not-for-mail, EXAMPLE.ORG, downstream.example.com.",
		"127.0.0.1:563 10.1.2.3 172.16.0.1 192.168.1.1 0.0.0.0 192.0.2.7 198.51.100.1 203.0.113.9",
		"[::]:563 ::1 2001:db8:1:2::/64 fd00::1 ::ffff:127.0.0.1",
	} {
		if got := scan(t, line); got != nil {
			t.Errorf("%s: findings = %v", line, got)
		}
	}
}

func TestScanPassesNamesThatOnlyLookLikeHosts(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"site.yaml, storage.reload, web.trusted-proxies, gonn_stats.md, load-compare.sh, README.md",
		"comp.lang.go comp.lang.* de.comp.os.linux alt.binaries.* news.announce.newgroups local.test",
		"15:07:41 2026-12-14T12:15:00.000+01:00 5.1.1 go1.27.5 1.2.3.4.5 std::vector",
	} {
		if got := scan(t, line); got != nil {
			t.Errorf("%s: findings = %v", line, got)
		}
	}
}

func TestScanAllowsExactlyTheExceptions(t *testing.T) {
	t.Parallel()
	text := "https://planted.org/ jo@planted.org ann@planted.org www.planted.org"
	got := scan(t, text, "planted.org", "jo@planted.org")
	want := []Finding{
		{File: "dir/page.md", Line: 1, Kind: MailAddress, Text: "ann@planted.org"},
		{File: "dir/page.md", Line: 1, Kind: HostName, Text: "www.planted.org"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("findings = %v; want %v", got, want)
	}
}
