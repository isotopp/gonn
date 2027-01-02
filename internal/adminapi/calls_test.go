package adminapi

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/control"
)

// statistics are the calls for read-only accounts. A new one is a decision, so it is
// entered here too.
var statistics = []string{"POST /session", "GET /session", "DELETE /session", "GET /site", "GET /attention", "GET /overview", "GET /stats",
	"GET /metrics/history", "GET /spam"}

// This goes through all registered calls, so a new one is tested without a line here.
// None runs an action, or says anything about the site, unless all is right.
func TestEachCallIsGuarded(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		full, readOnly := a.login("kris"), a.login("zoe")
		placeholder := regexp.MustCompile(`\{[^}]*\}`)
		for _, entry := range a.service.calls {
			method, path, _ := strings.Cut(entry.pattern, " ")
			path = placeholder.ReplaceAllString(strings.TrimPrefix(path, "/"), "x")
			refused := func(status int, code, path, body string, headers ...string) {
				t.Helper()
				got := a.expect(status, code, method, path, body, headers...)
				if strings.Contains(got.body, "news.example.net") || len(got.cookies) != 0 {
					t.Errorf("%s: %s", entry.pattern, got.text())
				}
			}
			forAll := slices.Contains(statistics, entry.pattern)
			if entry.readOnly != forAll {
				t.Errorf("%s is for read-only accounts: %v", entry.pattern, entry.readOnly)
			}
			if !entry.login {
				refused(401, "no_session", path, "", jsonType)
				refused(401, "no_session", path, "", jsonType, "Cookie: __Secure-gonn-session="+strings.Repeat("A", 43))
				refused(401, "no_session", path, "", jsonType, "Cookie: "+cookieName+"="+strings.Repeat("A", 43))
			}
			if !forAll {
				refused(403, "read_only", path, "", jsonType, readOnly)
			}
			for _, from := range []string{
				"Sec-Fetch-Site: cross-site", "Sec-Fetch-Site: same-site",
				"Origin: https://other.example", "Origin: https://news.example:8080", "Origin: http://news.example", "Origin: null",
			} {
				refused(403, "other_site", path, "", jsonType, full, from)
			}
			refused(409, "reload", path, "", jsonType, full, BuildHeader+": index-old")
			refused(409, "reload", path, "", jsonType, full, BuildHeader+": ")
			if method == "GET" {
				refused(400, "bad_request", path+"?no-such-field=1", "", full)
			} else {
				if method != "DELETE" {
					refused(415, "not_json", path, "{}", full)
					refused(415, "not_json", path, "{}", full, "Content-Type: text/plain")
					refused(400, "bad_request", path, `{"no-such-field":1}`, full, jsonType)
				}
				if entry.input != reflect.TypeFor[none]() {
					refused(413, "too_large", path, `"`+strings.Repeat("x", int(entry.maxBody))+`"`, full, jsonType)
				}
				if !entry.login {
					refused(400, "bad_request", path+"?no-such-field=1", "", full, jsonType)
				}
			}
			if entry.kind != nil && !entry.each {
				refused(400, "bad_request", path, "{}", full, jsonType) // It has no mark.
			}
			for _, name := range entry.actions {
				// ADR 0003: nobody makes an account to come back with.
				if strings.HasPrefix(name, "admin.") && name != "admin.log" {
					t.Errorf("%s runs %s", entry.pattern, name)
				}
			}
		}
		if got := a.ran(); len(got) != 0 {
			t.Errorf("these ran: %v", got)
		}
	})
}

func TestTheAnswers(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		full, readOnly := a.login("kris"), a.login("zoe")
		for _, c := range []struct{ path, cookie, want string }{
			{"session", full, `{"name":"kris","access":"full"}`},
			{"session", readOnly, `{"name":"zoe","access":"read-only"}`},
			{"site", readOnly, `{"name":"news.example.net"}`},
			{"attention", readOnly, `{"items":[]}`},
			{"overview", readOnly, `{"peers":[]}`},
			{"stats", full, `{"ran":"stats"}`},
			{"journal", full, `{"ran":"admin.log"}`},
			{"journal?by=zoe&about=local.a&limit=7", full, `{"ran":"admin.log"}`},
			{"journal?kind=login&action=reload&since=2026-12-30T14:00:00Z&until=2026-12-30T15:00:00Z&before=812", full, `{"ran":"admin.log"}`},
		} {
			got := a.expect(200, "", "GET", c.path, "", c.cookie, "Sec-Fetch-Site: same-origin")
			if got.body != c.want+"\n" || got.header.Get("Content-Type") != "application/json" || got.header.Get("Cache-Control") != "no-store" ||
				got.header.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(got.header.Get("Content-Security-Policy"), "default-src 'none'") {
				t.Errorf("GET %s: %s; want %s", c.path, got.text(), c.want)
			}
		}
		want := []ran{
			{"kris", control.Request{Action: "stats"}},
			{"kris", control.Request{Action: "admin.log", Args: []string{"", "", "50"}}},
			{"kris", control.Request{Action: "admin.log", Args: []string{"zoe", "local.a", "7"}}},
			{"kris", control.Request{Action: "admin.log", Args: []string{"", "", "50",
				"kind", "login", "action", "reload", "since", "2026-12-30T14:00:00Z", "until", "2026-12-30T15:00:00Z", "before", "812"}}},
		}
		if got := a.ran(); !reflect.DeepEqual(got, want) {
			t.Errorf("ran %v; want %v", got, want)
		}
		a.expect(400, "bad_request", "GET", "journal?limit=x", "", full)
		a.expect(400, "bad_request", "GET", "journal?by=a&by=b", "", full)
		a.expect(404, "not_found", "GET", "nothing", "", full)
		if got := a.expect(405, "wrong_method", "PUT", "session", "", full); got.header.Get("Allow") != "DELETE, GET, HEAD, POST" {
			t.Errorf("Allow: %s", got.header.Get("Allow"))
		}
	})
}

// A mistake in a registration shows at the first start, not at the first use.
func TestAWrongRegistrationPanics(t *testing.T) {
	t.Parallel()
	noArguments := func(*call, none) []string { return nil }
	pause := act("peer.pause", noArguments)
	thing := kind{name: "peer", actions: []string{"peer.list"}}
	for name, wrong := range map[string]func(*Service){
		"no action":                        func(s *Service) { handle(s, "POST /x", act("no.such", noArguments)) },
		"a GET that changes":               func(s *Service) { handle(s, "GET /x", pause, unmarked("a test")) },
		"a GET that checks":                func(s *Service) { handle(s, "GET /x", act("storage.check", noArguments)) },
		"a change for read-only users":     func(s *Service) { handle(s, "POST /x", pause, unmarked("a test"), forReadOnly) },
		"a change without a word on marks": func(s *Service) { handle(s, "POST /peers/{peer}", pause) },
		"no reason for no mark":            func(s *Service) { handle(s, "POST /peers/{peer}", pause, unmarked("")) },
		"a mark and none":                  func(s *Service) { handle(s, "POST /peers/{peer}", pause, changes(thing), unmarked("a test")) },
		"a mark for nothing":               func(s *Service) { handle(s, "POST /peers/{peer}", act("stats", noArguments), changes(thing)) },
		"a path without the thing":         func(s *Service) { handle(s, "POST /peers/{name}", pause, changes(thing)) },
		"a state that changes something": func(s *Service) {
			handle(s, "POST /peers/{peer}", pause, changes(kind{name: "peer", actions: []string{"peer.purge"}}))
		},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s was registered", name)
				}
			}()
			wrong(New(Options{}))
		}()
	}
}
