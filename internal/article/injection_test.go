package article_test

import (
	"net/netip"
	"testing"
	"time"

	"gonn/internal/article"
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
