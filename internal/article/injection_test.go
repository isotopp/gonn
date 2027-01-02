package article_test

import (
	"maps"
	"net/netip"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/article"
)

func TestInjectedPostingTrace(t *testing.T) {
	const proto = "From: reader@example.net\r\nSubject: Trace\r\nNewsgroups: local.test\r\n\r\nBody\r\n"
	const site = "submit.example.net"
	for _, test := range []struct {
		name      string
		trace     article.PostingTrace
		path      string
		injection string
	}{
		{
			name: "qualified DNS name",
			trace: article.PostingTrace{
				ClientIP:     netip.MustParseAddr("192.0.2.31"),
				ReverseNames: []string{"bad_name.example.net.", "Client.Example.NET."},
				ComplaintsTo: `"News Desk" <abuse@example.net>`,
			},
			path:      "submit.example.net!.POSTED.client.example.net!not-for-mail",
			injection: `submit.example.net; posting-host="client.example.net:192.0.2.31"; mail-complaints-to="\"News Desk\" <abuse@example.net>"`,
		},
		{
			name: "no suitable DNS name",
			trace: article.PostingTrace{
				ClientIP:     netip.MustParseAddr("2001:db8::31"),
				ReverseNames: []string{"localhost.", "invalid!name.example.net."},
			},
			path:      "submit.example.net!.POSTED.2001:db8::31!not-for-mail",
			injection: `submit.example.net; posting-host="2001:db8::31"`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			completed, err := article.CompletePost([]byte(proto), site, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			post, err := completed.Inject(site, test.trace, "fixture-account", [32]byte{})
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := article.Parse(post.Raw)
			if err != nil {
				t.Fatal(err)
			}
			if got := parsed.Headers.Get("Path"); got != test.path {
				t.Errorf("Path = %q, want %q", got, test.path)
			}
			if got := parsed.Headers.Get("Injection-Info"); got != test.injection {
				t.Errorf("Injection-Info = %q, want %q", got, test.injection)
			}
		})
	}
}

// inject completes and injects a post that has From, Newsgroups and Subject besides
// extra, at noon on 30 December 2026.
func inject(extra string) (article.InjectedPost, error) {
	proto, err := article.CompletePost(readerHeaders(extra), headerSite, time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))
	if err != nil {
		return article.InjectedPost{}, err
	}
	return proto.Inject(headerSite, article.PostingTrace{}, "fixture-account", [32]byte{})
}

// RFC 5537 sections 3.4.1 and 3.5: which posts an injecting agent takes, and when it
// adds Injection-Date.
func TestWhichPostsAreInjected(t *testing.T) {
	const (
		id    = "Message-ID: <a@example.net>\r\n"
		now   = "Wed, 30 Dec 2026 12:00:00 +0000"
		early = "Tue, 29 Dec 2026 12:00:00 +0000"
		limit = "Thu, 31 Dec 2026 12:00:00 +0000"
		late  = "Thu, 31 Dec 2026 12:00:01 +0000"

		refused = "refused"
	)
	for _, test := range []struct {
		name, extra string
		want        string // Injection-Date, empty if there is none
	}{
		{"neither Message-ID nor Date", "", now},
		{"only a Date", "Date: " + early + "\r\n", now},
		{"only a Message-ID", id, now},
		{"both, so maybe injected elsewhere too", id + "Date: " + early + "\r\n", ""},
		{"an Injection-Date", "Injection-Date: " + early + "\r\n", early},
		{"a Date that is no date", "Date: tomorrow\r\n", refused},

		{"a Date 24 hours ahead", "Date: " + limit + "\r\n", now},
		{"a Date further ahead", "Date: " + late + "\r\n", refused},
		{"the same with a Message-ID", id + "Date: " + late + "\r\n", refused},
		{"the same with an older Injection-Date", id + "Date: " + late + "\r\nInjection-Date: " + now + "\r\n", refused},
		{"an Injection-Date 24 hours ahead", "Injection-Date: " + limit + "\r\n", limit},
		{"an Injection-Date further ahead", "Injection-Date: " + late + "\r\n", refused},

		{"Xref", "Xref: news.example local.test:1\r\n", refused},
		{"Injection-Info", "Injection-Info: news.example\r\n", refused},
		{"Also-Control", "Also-Control: cancel <b@example.net>\r\n", refused},
		{"Path", "Path: client.example!x\r\n", now},
		{"two Paths", "Path: x\r\nPath: y\r\n", refused},
		{"Path with POSTED", "Path: a.example!.POSTED!x\r\n", refused},
		{"Path with posted and a host", "Path: a.example!.posted.b.example!x\r\n", refused},
		{"Path with a host named POSTED", "Path: a.example!POSTED!x\r\n", now},
		{"two Message-IDs", id + id, refused},
		{"a bad Message-ID", "Message-ID: <a@b@c>\r\n", refused},

		{"cancel", "Control: cancel <b@example.net>\r\n", now},
		{"Supersedes", "Supersedes: <b@example.net>\r\n", now},
		{"both of them", "Control: cancel <b@example.net>\r\nSupersedes: <b@example.net>\r\n", refused},
		{"cancel of nothing", "Control: cancel\r\n", refused},
		{"another control message", "Control: newgroup local.new\r\n", refused},
		{"cancel of itself", id + "Control: cancel <a@example.net>\r\n", refused},
		{"Supersedes of itself", id + "Supersedes: <a@example.net>\r\n", refused},
		{"Supersedes of two", "Supersedes: <b@example.net> <c@example.net>\r\n", refused},
	} {
		post, err := inject(test.extra)
		if (err != nil) != (test.want == refused) {
			t.Errorf("%s: %v; want it refused: %v", test.name, err, test.want == refused)
			continue
		}
		if err != nil {
			continue
		}
		parsed, err := article.Parse(post.Raw)
		if err != nil {
			t.Errorf("%s: %v", test.name, err)
		} else if got := parsed.Headers.Get("Injection-Date"); got != test.want {
			t.Errorf("%s: Injection-Date is %q, want %q", test.name, got, test.want)
		}
	}
}

// randomLock is a new lock: 32 bytes in Base64.
var randomLock = regexp.MustCompile(`sha256:[A-Za-z0-9+/]{43}=`)

// A field that gonn replaces goes with all of its lines. Otherwise they would
// continue the field before it. All others keep their bytes and their order.
func TestInjectDropsWholeFields(t *testing.T) {
	const date = "Date: Wed, 30 Dec 2026 12:00:00 +0000\r\n"
	for _, test := range []struct {
		name, extra, kept string
		added             map[string]string
	}{
		{
			"withdrawal",
			"X-One: 1\r\n folded\r\n" +
				"cancel-lock: x-other:YWJj\r\n (secret) bad\r\n\t(tab)\r\n" +
				"Path:\r\n client.example!\r\n\tx\r\n" +
				"X-Two: 2\r\n\tfolded\r\n" +
				"CANCEL-KEY: x-other:YQ==\r\n (secret)\r\n" +
				"Message-ID:\r\n <a@10.0.0.1>\r\n" +
				"Supersedes: <b@example.net>\r\n" + date,
			"X-One: 1\r\n folded\r\nX-Two: 2\r\n\tfolded\r\nSupersedes: <b@example.net>\r\n" + date +
				"Message-ID: <a@submit.example.net>\r\n",
			map[string]string{
				"Path":           "submit.example.net!.POSTED!client.example! x",
				"Injection-Info": "submit.example.net",
				"Cancel-Key":     "x-other:YQ== sha256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
				"Cancel-Lock":    "x-other:YWJj sha256:random",
			},
		},
		{
			"no withdrawal, so Cancel-Key stays",
			"Message-ID: <a@example.net>\r\nCancel-Key: x-other:YQ==\r\n (note)\r\n" + date,
			"Message-ID: <a@example.net>\r\nCancel-Key: x-other:YQ==\r\n (note)\r\n" + date,
			map[string]string{
				"Path":           "submit.example.net!.POSTED!not-for-mail",
				"Injection-Info": "submit.example.net",
				"Cancel-Lock":    "sha256:random",
			},
		},
	} {
		post, err := inject(test.extra)
		if err != nil {
			t.Errorf("%s: %v", test.name, err)
			continue
		}
		before, _, _ := strings.Cut(string(readerHeaders("")), "\r\n\r\n")
		added, found := strings.CutPrefix(string(post.Raw), before+"\r\n"+test.kept)
		header, body, _ := strings.Cut(added, "\r\n\r\n")
		if !found || body != "Body\r\n" {
			t.Errorf("%s: the article is\n%s\nwant after From, Newsgroups and Subject\n%s", test.name, post.Raw, test.kept)
			continue
		}
		// The order of what gonn adds, and how it folds it, are free.
		got := map[string]string{}
		for _, field := range strings.Split(strings.ReplaceAll(header, "\r\n ", " "), "\r\n") {
			name, value, _ := strings.Cut(field, ": ")
			if name == "Cancel-Lock" {
				value = randomLock.ReplaceAllString(value, "sha256:random")
			}
			got[name] += value
		}
		if !maps.Equal(got, test.added) {
			t.Errorf("%s: gonn added\n%q\nwant\n%q", test.name, got, test.added)
		}
	}
}

// Newsreaders without a name of their own put their address in a Message-ID. One
// from a private network (RFC 1918) or an IPv4 loopback address is not unique.
func TestPrivateAddressesInAMessageID(t *testing.T) {
	for domain, want := range map[string]string{
		"127.0.0.1": headerSite, "[127.0.0.1]": headerSite, "10.1.2.3": headerSite, "172.16.0.1": headerSite, "[192.168.0.1]": headerSite,
		"192.0.2.1": "192.0.2.1", "[192.0.2.1]": "[192.0.2.1]", "[::1]": "[::1]", "[fd00::1]": "[fd00::1]", "example.net": "example.net", "localhost": "localhost",
	} {
		post, err := inject("Message-ID: <a.b@" + domain + ">\r\n")
		if err != nil {
			t.Errorf("%s: %v", domain, err)
			continue
		}
		id := "<a.b@" + want + ">"
		if post.Parsed.MessageID != id || strings.Count(string(post.Raw), "\r\nMessage-ID: ") != 1 || !strings.Contains(string(post.Raw), "\r\nMessage-ID: "+id+"\r\n") {
			t.Errorf("%s: the Message-ID is %s in\n%s\nwant %s", domain, post.Parsed.MessageID, post.Raw, id)
		}
	}
}

// A name of a client stands in the trace only up to the 253 octets that DNS allows.
func TestLongestReverseName(t *testing.T) {
	longest := strings.Repeat("a23456789.", 25) + "net" // 253 octets
	for name, want := range map[string]string{longest: longest, "a" + longest: "192.0.2.31"} {
		proto, err := article.CompletePost(readerHeaders(""), headerSite, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		post, err := proto.Inject(headerSite, article.PostingTrace{ClientIP: netip.MustParseAddr("192.0.2.31"), ReverseNames: []string{name}}, "fixture-account", [32]byte{})
		if err != nil {
			t.Fatal(err)
		}
		if got := post.Parsed.Headers.Get("Path"); got != headerSite+"!.POSTED."+want+"!not-for-mail" {
			t.Errorf("Path = %q with a name of %d octets", got, len(name))
		}
	}
}
