package tests

import (
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// TestPeerExampleProgram runs the program of the handbook for peers against a
// daemon. A proxy between them makes what is hard to time otherwise: somebody
// else who saves first, an answer that gets lost, and a busy server.
func TestPeerExampleProgram(t *testing.T) {
	t.Parallel()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	program, err := filepath.Abs("../docs/peer/examples/gonn-feed.py")
	if err != nil {
		t.Fatal(err)
	}

	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	t.Cleanup(startControlTestDaemon(t, binary, site))
	setDownstream(t, binary, site, "127.0.0.1:1")
	configureBidirectionalInbound(t, binary, site)
	gonn := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	gonn("peer", "subscription", "limit", "down", "*")
	gonn("peer", "subscription", "request", "down", "comp.lang.*,sci.*")
	gonn("config", "set", "web.address", "127.0.0.1:0")
	gonn("config", "set", "web.enabled", "true")
	for _, group := range []string{"comp.lang.c", "comp.misc", "sci.math"} {
		gonn("group", "add", group)
	}
	proxy := newPeerProxy(t, site, transitTestAddress(t, gonn("stats"), "management HTTPS"))

	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("ca.pem", proxy.certificate)
	write("feeds.ini", "[DEFAULT]\nlogin = login\nca = ca.pem\nstate = .\n[news]\naddress = "+proxy.url+"\nrequest = wanted\n")
	login := func(password string) {
		t.Helper()
		write("login", "machine 127.0.0.1 login down-inbound password "+password+"\n")
	}
	login("fixture-downstream-inbound")

	// run starts the program, and checks its exit status, how many requests of
	// each method it sent, and what the peer's request is after it.
	run := func(status, gets, puts int, requested string, args ...string) string {
		t.Helper()
		proxy.count(t) // forget earlier ones
		command := exec.CommandContext(t.Context(), python, append([]string{program, filepath.Join(dir, "feeds.ini")}, args...)...)
		output, err := command.CombinedOutput()
		if command.ProcessState == nil {
			t.Fatal(err)
		}
		if got := command.ProcessState.ExitCode(); got != status {
			t.Fatalf("%q ended with status %d, want %d\n%s", args, got, status, output)
		}
		if got, want := proxy.count(t), fmt.Sprintf("%d GET, %d PUT", gets, puts); got != want {
			t.Errorf("%q sent %s, want %s\n%s", args, got, want, output)
		}
		if got := gonn("peer", "subscription", "show", "down"); !strings.Contains(got, "\nrequested: "+requested+"\n") {
			t.Errorf("after %q the subscription is\n%swant the request %s", args, got, requested)
		}
		return string(output)
	}

	// A busy server is asked again after the time it names.
	proxy.next(busy("0", http.StatusServiceUnavailable))
	if shown := run(0, 2, 0, "comp.lang.*,sci.*", "show"); !strings.Contains(shown, "comp.lang.c") || strings.Contains(shown, "comp.misc") {
		t.Errorf("show prints\n%s", shown)
	}
	// Somebody saves first: both changes are in the result. The exclusion takes
	// the place of the pattern it cancels.
	proxy.nextPut(func(w http.ResponseWriter, r *http.Request, forward http.Handler) {
		gonn("peer", "subscription", "request", "down", "comp.lang.*,sci.*,comp.misc")
		forward.ServeHTTP(w, r)
	})
	added := run(0, 2, 2, "comp.lang.*,comp.misc,!sci.*,alt.*", "add", "!sci.*", "alt.*")
	if !strings.Contains(added, "alt.* selects nothing") || strings.Contains(added, "comp.misc selects") {
		t.Errorf("add prints\n%s", added)
	}
	// The answer gets lost: the program looks, and does not send it again.
	proxy.nextPut(func(_ http.ResponseWriter, r *http.Request, forward http.Handler) {
		forward.ServeHTTP(httptest.NewRecorder(), r)
		panic(http.ErrAbortHandler)
	})
	run(0, 2, 1, "comp.lang.*,comp.misc,!sci.*", "remove", "alt.*")
	run(2, 1, 1, "comp.lang.*,comp.misc,!sci.*", "set", "comp*")

	// A file is saved once, and an empty one not at all.
	write("wanted", "# mine\ncomp.*   # all\nsci.math\n")
	run(3, 1, 1, "comp.*,sci.math", "apply")
	run(0, 1, 0, "comp.*,sci.math", "apply")
	write("wanted", "\n")
	run(2, 0, 0, "comp.*,sci.math", "apply")

	run(0, 1, 0, "comp.*,sci.math", "watch")
	gonn("group", "add", "comp.new")
	if news := run(3, 1, 0, "comp.*,sci.math", "watch"); !strings.Contains(news, "new group comp.new") || strings.Contains(news, "comp.misc") {
		t.Errorf("watch prints\n%s", news)
	}

	// A lockout is too long to wait for, and a rejected login is not repeated.
	proxy.next(busy("900", http.StatusTooManyRequests))
	run(5, 1, 0, "comp.*,sci.math", "show")
	login("wrong")
	run(4, 1, 0, "comp.*,sci.math", "add", "alt.*")
}

// peerProxy passes requests on to a daemon, and lets a test play with the
// next one.
type peerProxy struct {
	url, certificate string

	mu          sync.Mutex
	get, put    int
	any, saving peerTrick
}

type peerTrick func(w http.ResponseWriter, r *http.Request, forward http.Handler)

func newPeerProxy(t *testing.T, site, address string) *peerProxy {
	t.Helper()
	forward := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "https", Host: address})
	transport := &http.Transport{TLSClientConfig: transitTestCertificate(t, site)}
	t.Cleanup(transport.CloseIdleConnections)
	forward.Transport = transport
	proxy := &peerProxy{}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxy.mu.Lock()
		trick := proxy.any
		proxy.any = nil
		if r.Method == http.MethodPut {
			proxy.put++
			if trick == nil {
				trick, proxy.saving = proxy.saving, nil
			}
		} else {
			proxy.get++
		}
		proxy.mu.Unlock()
		if trick != nil {
			trick(w, r, forward)
			return
		}
		forward.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	proxy.url = server.URL + "/peers/api/v1/down/subscription"
	proxy.certificate = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
	return proxy
}

// next plays with the next request, nextPut with the next PUT.
func (p *peerProxy) next(trick peerTrick)    { p.mu.Lock(); defer p.mu.Unlock(); p.any = trick }
func (p *peerProxy) nextPut(trick peerTrick) { p.mu.Lock(); defer p.mu.Unlock(); p.saving = trick }

// count returns how many requests came since the last count.
func (p *peerProxy) count(t *testing.T) string {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	counted := fmt.Sprintf("%d GET, %d PUT", p.get, p.put)
	p.get, p.put = 0, 0
	return counted
}

// busy refuses a request as a server does that is busy or locks an address out.
func busy(after string, status int) peerTrick {
	return func(w http.ResponseWriter, _ *http.Request, _ http.Handler) {
		w.Header().Set("Retry-After", after)
		http.Error(w, "busy", status)
	}
}
