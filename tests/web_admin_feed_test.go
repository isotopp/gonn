package tests

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// openAdminApp switches the admin app of a running site on, and logs kris in.
func openAdminApp(t *testing.T, binary, site string) *adminBrowser {
	t.Helper()
	secret := filepath.Join(t.TempDir(), "password")
	writeFile(t, secret, "fixture-admin\n")
	for _, args := range [][]string{
		{"admin", "add", "kris", "--password-file", secret}, {"config", "set", "web.address", "127.0.0.1:0"},
		{"config", "set", "web.admin", "true"}, {"config", "set", "web.enabled", "true"},
	} {
		controlTestCommand(t, binary, site, true, args...)
	}
	transport := &http.Transport{TLSClientConfig: transitTestCertificate(t, site), DisableKeepAlives: true}
	kris := &adminBrowser{t: t, client: &http.Client{Transport: transport, Timeout: daemonGuard()},
		base: "https://" + transitTestAddress(t, controlTestCommand(t, binary, site, true, "stats"), "management HTTPS")}
	kris.build = regexp.MustCompile(`src="/admin/v1/assets/([^"]+)\.js"`).FindStringSubmatch(kris.call(200, "GET", "/admin/", ""))[1]
	kris.call(200, "POST", "/admin/api/session", `{"name":"kris","password":"fixture-admin"}`)
	return kris
}

// A feed between two sites that is set up in the browser on both carries an article. The
// stored password then goes nowhere else, whatever the browser asks for.
func TestAFeedSetUpInTheBrowser(t *testing.T) {
	t.Parallel()
	const password, staff = "fixture-feed-password", "fixture-staff-password"
	binary := buildControlTestBinary(t)
	from, to := shortControlTestDir(t), shortControlTestDir(t)
	log := &daemonLog{}
	for _, site := range []string{from, to} {
		initControlTestSite(t, binary, site)
		process, stopped := startLoggedControlTestProcess(t, binary, site, log)
		t.Cleanup(func() { stopControlTestProcess(t, process, stopped) })
		controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	}
	controlTestCommand(t, binary, from, true, "config", "set", "path-identity", "from.example.net")
	sender, receiver := openAdminApp(t, binary, from), openAdminApp(t, binary, to)
	var answers strings.Builder
	// change sends the mark of the peer as it is now, or none for a new one.
	change := func(b *adminBrowser, want int, method, path, body string) string {
		t.Helper()
		peer, _, _ := strings.Cut(path, "/")
		var present struct{ Mark string }
		b.mark = "none"
		if status, text := b.try("GET", "/admin/api/peers/"+peer, ""); status == 200 {
			if err := json.Unmarshal([]byte(text), &present); err != nil {
				t.Fatal(err)
			}
			b.mark = present.Mark
			answers.WriteString(text)
		}
		text := b.call(want, method, "/admin/api/peers/"+path, body)
		answers.WriteString(text)
		return text
	}

	change(receiver, 200, "POST", "from/inbound", `{"username":"sender","password":"`+password+`","path_identities":["from.example.net"]}`)
	address := transitTestAddress(t, controlTestCommand(t, binary, to, true, "stats"), "NNTP implicit TLS")
	feed := `{"address":"` + address + `","username":"sender","tls_name":"localhost","paused":true`
	change(sender, 200, "POST", "down/outbound", feed+`,"password":"`+password+`"}`)
	// The browser names no file, so the certificate of the test needs the command.
	certificate, err := os.ReadFile(filepath.Join(to, "tls", "cert.pem"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(from, "peers", "down.pem"), string(certificate))
	controlTestCommand(t, binary, from, true, "peer", "outbound", "set", "down", "--tls-ca", "peers/down.pem")
	change(sender, 200, "POST", "down/limit", `{"groups":"local.*"}`)
	change(sender, 200, "POST", "down/request", `{"groups":"local.carried"}`)

	configureIHAVEPeer(t, binary, from)
	in, reader := dialIHAVEPeer(t, binary, from)
	defer in.Close()
	send := func(id string) {
		t.Helper()
		offerArticle(t, in, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", "fixture\r\n"), 235)
	}
	arrived := func(count string) {
		t.Helper()
		waitUntil(t, count+" articles at the other site", func() (bool, any) {
			stats := controlTestCommand(t, binary, to, true, "stats")
			return strings.Contains(stats, "articles accepted: "+count+"\n"), stats
		})
	}
	send("<first@example.net>")
	expectPeerFlowStatus(t, binary, from, "outbound: paused", "outbound queue: 1 waiting")
	change(sender, 200, "POST", "down/resume", `{"direction":"outbound"}`)
	arrived("1")

	for what, body := range map[string]string{
		"address":  `{"address":"localhost:9","username":"sender"}`,
		"TLS mode": `{"address":"` + address + `","username":"sender","tls_mode":"starttls"}`,
		"TLS name": `{"tls_name":"LOCALHOST"}`,
	} {
		if got := change(sender, 422, "POST", "down/outbound", body); !strings.Contains(got, "needs the password too") {
			t.Errorf("another %s: %s", what, got)
		}
	}
	// The same address needs none, and the feed goes on with the stored password.
	change(sender, 200, "POST", "down/outbound", `{"address":"`+address+`","username":"sender","tls_mode":"implicit","tls_name":"localhost","connections":2}`)
	change(sender, 200, "POST", "down/path-identities", `{"path_identities":["Third.Example"]}`)
	send("<second@example.net>")
	arrived("2")
	expectPeerFlowStatus(t, binary, from, "path identities: third.example", "outbound: active ("+address+" as sender)", "at most 2")

	subscription := func(want int, password string) {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), "GET", sender.base+"/peers/api/v1/down/subscription", nil)
		if err != nil {
			t.Fatal(err)
		}
		r.SetBasicAuth("anna", password)
		resp, err := sender.client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("the login of the staff: %d; want %d", resp.StatusCode, want)
		}
	}
	change(sender, 200, "POST", "down/logins/anna", `{"password":"`+staff+`"}`)
	subscription(200, staff)
	change(sender, 200, "POST", "down/logins/anna/password", `{"password":"`+staff+`-2"}`)
	subscription(401, staff)
	subscription(200, staff+"-2")
	change(sender, 200, "DELETE", "down/logins/anna", "")
	subscription(401, staff+"-2")

	// The password ends with the agreement: neither the same peer nor a legacy one has it.
	if got := change(sender, 422, "POST", "down/legacy/outbound", `{"address":"localhost:9"}`); !strings.Contains(got, "has an NNTP login and cannot be legacy") {
		t.Errorf("a legacy feed beside the login: %s", got)
	}
	change(sender, 200, "DELETE", "down/outbound", "")
	again := `{"address":"` + address + `","username":"sender"}`
	change(sender, 422, "POST", "down/outbound", again)
	change(sender, 200, "POST", "down/legacy/outbound", `{"address":"localhost:9","paused":true}`)
	change(sender, 422, "POST", "down/outbound", again)
	change(sender, 200, "DELETE", "down/legacy/outbound", "")
	change(sender, 422, "POST", "down/outbound", again)
	change(sender, 200, "DELETE", "down", "")
	change(sender, 422, "POST", "down/outbound", again)
	controlTestCommand(t, binary, from, true, "reload")
	change(sender, 422, "POST", "down/outbound", again)

	change(sender, 200, "POST", "inn/legacy/inbound", `{"from":["192.0.2.1","192.0.2.0/28"]}`)
	if got := controlTestCommand(t, binary, from, true, "peer", "list"); !strings.Contains(got, "inn\tlegacy,inbound\t192.0.2.1,192.0.2.0/28\n") {
		t.Errorf("the peers: %s", got)
	}

	journal := sender.call(200, "GET", "/admin/api/journal?limit=200", "") + receiver.call(200, "GET", "/admin/api/journal?limit=200", "")
	if !strings.Contains(journal, `"peer.outbound.set"`) || !strings.Contains(journal, "tls-name=LOCALHOST") {
		t.Errorf("the journal: %s", journal)
	}
	for where, text := range map[string]string{"an answer": answers.String(), "the journal": journal, "the log": strings.Join(log.lines(), "\n")} {
		for _, hidden := range []string{password, staff, "argon2"} {
			if strings.Contains(text, hidden) {
				t.Errorf("%s has %q", where, hidden)
			}
		}
	}
}
