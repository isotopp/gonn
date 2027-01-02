package readerapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/storage"
	"github.com/isotopp/gonn/internal/userdb"
	"github.com/isotopp/gonn/internal/weblogin"
	"github.com/isotopp/gonn/internal/webserver"
)

// crowd is the interface with many accounts, each with a session, on a
// server with the times of the real one, and calls of its own:
//
//	GET /held           answers when release is closed
//	GET /broken         fails as the query says
//	GET /large          gives an attachment of 1 MiB
//	PUT /word           takes a body
//	PUT /long           takes one of up to longBody bytes
type crowd struct {
	t       *testing.T
	client  *http.Client
	web     *counters.WebReader
	release chan struct{}
}

const longBody = maxBody + 1000

var largeReply = bytes.Repeat([]byte("x"), 1<<20)

func testCrowd(t *testing.T, http2 bool, size int, run func(*testing.T, *crowd)) {
	t.Helper()
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		accounts := "users:\n"
		for user := range size {
			accounts += fmt.Sprintf("  - {username: user%d, account-id: %s, groups: 'local.*', verifier: '$argon2id$v=19$m=65536,t=3,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA'}\n", user, crowdAccount(user))
		}
		if err := os.WriteFile(filepath.Join(dir, reader.AccountsFile), []byte(accounts), 0o600); err != nil {
			t.Fatal(err)
		}
		var settings reader.Settings
		var err error
		if settings.Accounts, err = reader.ReadAccounts(dir); err != nil {
			t.Fatal(err)
		}
		users := userdb.Open(filepath.Join(dir, "users"))
		defer users.Close()
		c := &crowd{t: t, web: new(counters.WebReader), release: make(chan struct{})}
		s := New(Options{
			Readers: reader.New(reader.Options{Storage: storage.Fixed(storage.Configuration{}, nil, nil)}, settings), Users: users, Counters: c.web,
			Logins: weblogin.New(loginguard.New(loginguard.Options{}, nil, nil), nil),
		}).(*service)
		handle(s, "GET /held", func(_ *service, call *call, _ none) (any, error) {
			call.DB.Return()
			select {
			case <-c.release:
				return "released", nil
			case <-call.Context().Done():
				return nil, call.Context().Err()
			}
		})
		handle(s, "GET /broken", func(_ *service, call *call, _ none) (any, error) {
			if call.URL.RawQuery == "panic" {
				panic("broken")
			}
			return nil, errors.New("disk on fire")
		})
		handle(s, "GET /large", func(*service, *call, none) (any, error) {
			return data{contentType: "application/octet-stream", body: largeReply}, nil
		})
		word := func(_ *service, _ *call, in string) (any, error) { return len(in), nil }
		handle(s, "PUT /word", word)
		handleUpTo(s, "PUT /long", func() int64 { return longBody }, word)
		for user := range size {
			db, err := users.Borrow(t.Context(), crowdAccount(user))
			if err != nil {
				t.Fatal(err)
			}
			mark := fmt.Sprintf("%x", sha256.Sum256([]byte(settings.Accounts["user0"].Verifier)))
			if err := db.AddSession(t.Context(), sha256.Sum256(crowdSecret(user, 0)), mark); err != nil {
				t.Fatal(err)
			}
			db.Return()
		}
		server := httptest.NewTestServer(t, nil)
		server.EnableHTTP2 = http2
		server.Config = webserver.New(s)
		server.Config.ErrorLog = log.New(io.Discard, "", 0)
		c.client = server.Client()
		transport := c.client.Transport.(*http.Transport)
		transport.HTTP2 = &http.HTTP2Config{MaxReceiveBufferPerStream: 64 << 10}
		defer server.Close()
		run(t, c)
	})
}

func crowdAccount(user int) string { return fmt.Sprintf("f6f2859421fa0b73e7ce6e4432b2e1%02d", user) }

// crowdSecret is the secret of a user's session, or of none when guess is
// not 0.
func crowdSecret(user int, guess byte) []byte {
	secret := make([]byte, secretSize)
	secret[0], secret[1] = byte(user), guess
	return secret
}

func crowdCookie(user int, who byte) string {
	return cookieName + "=" + crowdAccount(user) + "." + base64.RawURLEncoding.EncodeToString(crowdSecret(user, who))
}

// Who sends a request: the user, or a stranger who knows the account's ID.
const (
	owner    = 0
	stranger = 1
)

// start sends a request. The reply is not read.
func (c *crowd) start(user int, who byte, method, path string, body io.Reader) (*http.Response, error) {
	r, err := http.NewRequestWithContext(c.t.Context(), method, "https://news.example"+Prefix+path, body)
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", crowdCookie(user, who))
	return c.client.Do(r)
}

// hold starts requests of a user that wait, and returns the channel of their
// statuses.
func (c *crowd) hold(user, count int) <-chan int {
	statuses := make(chan int, count)
	for range count {
		go func() {
			response, err := c.start(user, owner, "GET", "held", nil)
			if err != nil {
				statuses <- 0
				return
			}
			_ = response.Body.Close()
			statuses <- response.StatusCode
		}()
	}
	synctest.Wait()
	return statuses
}

// expect sends a request and checks the status, the code, and that a refusal
// says when to try again.
func (c *crowd) expect(status int, code string, user int, who byte, method, path, body string) {
	c.t.Helper()
	response, err := c.start(user, who, method, path, strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	defer response.Body.Close()
	var got struct{ Error struct{ Code string } }
	text, _ := io.ReadAll(response.Body)
	if code != "" {
		_ = json.Unmarshal(text, &got)
	}
	if response.StatusCode != status || got.Error.Code != code {
		c.t.Errorf("%s %s of user %d = %d %.100s; want %d %s", method, path, user, response.StatusCode, text, status, code)
	}
	if status == 429 || status == 503 {
		if after := response.Header.Get("Retry-After"); after != "1" {
			c.t.Errorf("%d with Retry-After %q", status, after)
		}
	}
}

func (c *crowd) finish(held ...<-chan int) {
	c.t.Helper()
	close(c.release)
	for _, statuses := range held {
		for range cap(statuses) {
			if status := <-statuses; status != http.StatusOK {
				c.t.Errorf("a request with a place got %d", status)
			}
		}
	}
}

func TestAUserHasEightRequestsAtOnce(t *testing.T) {
	testCrowd(t, true, 3, func(t *testing.T, c *crowd) {
		seven := c.hold(1, 7)
		for range 20 {
			c.expect(401, "no_session", 1, stranger, "GET", "session", "")
		}
		eighth := c.hold(1, 1)
		c.expect(429, "too_many_requests", 1, owner, "GET", "session", "")
		c.expect(429, "too_many_requests", 1, owner, "PUT", "word", `"a"`)
		c.expect(200, "", 2, owner, "GET", "session", "")
		c.finish(seven, eighth)
		c.expect(200, "", 1, owner, "GET", "session", "")
	})
}

func TestTheSiteHasSixtyFourRequestsAtOnce(t *testing.T) {
	testCrowd(t, true, 37, func(t *testing.T, c *crowd) {
		var held []<-chan int
		for user := range 4 {
			held = append(held, c.hold(user, 8))
		}
		for user := range 32 {
			held = append(held, c.hold(4+user, 1))
		}
		c.expect(503, "busy", 36, owner, "GET", "session", "")
		c.expect(503, "busy", 36, owner, "PUT", "word", `"a"`)
		c.expect(429, "too_many_requests", 1, owner, "GET", "session", "")
		// Who has no session learns nothing of it, and a login still works.
		c.expect(401, "no_session", 36, stranger, "GET", "session", "")
		c.expect(401, "login_failed", 36, stranger, "POST", "session", `{"username":"user36","password":"x"}`)
		if got := c.web.Snapshot(); got.Running != 64 || got.OverSite != 2 || got.OverUser != 1 || got.Sessions != 37 {
			t.Errorf("running %d, over the limits %d and %d, sessions %d", got.Running, got.OverSite, got.OverUser, got.Sessions)
		}
		c.finish(held...)
		c.expect(200, "", 36, owner, "GET", "session", "")
		if got := c.web.Snapshot(); got.Running != 0 {
			t.Errorf("%d still running", got.Running)
		}
	})
}

// The second half of the site's places is for users who have none. Otherwise
// eight users who ask without a pause would keep everybody else out.
func TestABusySiteGivesEachUserOnePlace(t *testing.T) {
	testCrowd(t, true, 6, func(t *testing.T, c *crowd) {
		var held []<-chan int
		for user := range 3 {
			held = append(held, c.hold(user, 8))
		}
		held = append(held, c.hold(3, 7), c.hold(4, 1))
		c.expect(503, "busy", 3, owner, "GET", "session", "")
		c.expect(503, "busy", 4, owner, "PUT", "word", `"a"`)
		c.expect(200, "", 5, owner, "GET", "session", "")
		c.expect(200, "", 5, owner, "PUT", "word", `"a"`)
		c.finish(held...)
		c.expect(200, "", 3, owner, "GET", "session", "")
	})
}

// A body on its way has one of the user's places and none of the site's.
func TestSlowUploadsHoldOnlyTheirUser(t *testing.T) {
	testCrowd(t, true, 9, func(t *testing.T, c *crowd) {
		var uploads []*io.PipeWriter
		statuses := make(chan int, 64)
		for i := range 64 {
			body, upload := io.Pipe()
			uploads = append(uploads, upload)
			go func() {
				response, err := c.start(i/8, owner, "PUT", "word", body)
				if err != nil {
					statuses <- 0
					return
				}
				_ = response.Body.Close()
				statuses <- response.StatusCode
			}()
		}
		synctest.Wait()
		c.expect(429, "too_many_requests", 1, owner, "GET", "session", "")
		c.expect(200, "", 8, owner, "GET", "session", "")
		// One after the other, or they could reach the limit of the site.
		for _, upload := range uploads {
			_, _ = io.WriteString(upload, `"a"`)
			_ = upload.Close()
			if status := <-statuses; status != http.StatusOK {
				t.Errorf("an upload got %d", status)
			}
		}
	})
}

// A client that does not read its replies has no place any more, so the same
// user's other requests go through. But gonn keeps only so many replies.
func TestAClientThatStopsReadingHoldsNoPlace(t *testing.T) {
	for _, http2 := range []bool{false, true} {
		t.Run(map[bool]string{false: "HTTP/1.1", true: "HTTP/2"}[http2], func(t *testing.T) {
			testCrowd(t, http2, 3, func(t *testing.T, c *crowd) {
				dial := c.client.Transport.(*http.Transport).DialTLSContext
				c.client.Transport.(*http.Transport).DialTLSContext = smallNetwork(dial)
				stall := func(count int) {
					for range count {
						response, err := c.start(1, owner, "GET", "large", nil)
						if err != nil {
							t.Fatal(err)
						}
						t.Cleanup(func() { _ = response.Body.Close() })
						if response.StatusCode != http.StatusOK {
							t.Fatalf("a large reply got %d", response.StatusCode)
						}
					}
					synctest.Wait()
				}
				stall(maxWorking + 2)
				if got := c.web.Snapshot(); got.Running != 0 {
					t.Errorf("%d requests hold a place", got.Running)
				}
				c.expect(200, "", 1, owner, "GET", "session", "")
				stall(maxOfUser - maxWorking - 2)
				c.expect(429, "too_many_requests", 1, owner, "GET", "session", "")
				c.expect(200, "", 2, owner, "GET", "session", "")
				// Over HTTP/1.1 the attempt to say goodbye takes 5 s more.
				time.Sleep(webserver.Timeout + 6*time.Second)
				c.expect(200, "", 1, owner, "GET", "session", "")
			})
		})
	}
}

func TestTheSizeOfABody(t *testing.T) {
	testCrowd(t, false, 2, func(t *testing.T, c *crowd) {
		text := func(size int) string { return `"` + strings.Repeat("x", size-2) + `"` }
		c.expect(200, "", 1, owner, "PUT", "word", text(1<<20))
		c.expect(413, "too_large", 1, owner, "PUT", "word", text(1<<20+1))
		c.expect(200, "", 1, owner, "PUT", "long", text(longBody))
		c.expect(413, "too_large", 1, owner, "PUT", "long", text(longBody+1))
	})
}

// gonn's own work may take longer than the server waits for a client.
func TestALongCallIsAnswered(t *testing.T) {
	for _, http2 := range []bool{false, true} {
		t.Run(map[bool]string{false: "HTTP/1.1", true: "HTTP/2"}[http2], func(t *testing.T) {
			testCrowd(t, http2, 2, func(t *testing.T, c *crowd) {
				held := c.hold(1, 1)
				time.Sleep(time.Minute)
				c.finish(held)
			})
		})
	}
}

func TestRequestsAreCountedByCallAndResult(t *testing.T) {
	testCrowd(t, true, 2, func(t *testing.T, c *crowd) {
		c.expect(200, "", 1, owner, "PUT", "word", `"a"`)
		c.expect(400, "bad_request", 1, owner, "PUT", "word", `1`)
		c.expect(401, "no_session", 1, stranger, "PUT", "word", `"a"`)
		c.expect(500, "internal", 1, owner, "GET", "broken", "")
		if response, err := c.start(1, owner, "GET", "broken?panic", nil); err == nil {
			t.Errorf("a panic got %d", response.StatusCode)
		}
		c.expect(404, "not_found", 1, owner, "GET", "invented/by/a/client", "")
		c.expect(405, "wrong_method", 1, owner, "DELETE", "word", "")

		ctx, leave := context.WithCancel(t.Context())
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			r, _ := http.NewRequestWithContext(ctx, "GET", "https://news.example"+Prefix+"held", nil)
			r.Header.Set("Cookie", crowdCookie(1, owner))
			if response, err := c.client.Do(r); err == nil {
				t.Errorf("a client that left got %d", response.StatusCode)
			}
		}()
		synctest.Wait()
		time.Sleep(time.Second)
		leave()
		<-ended
		synctest.Wait()

		got := c.web.Snapshot()
		calls := make(map[string][4]int64)
		for _, call := range got.Calls {
			if call.Requests != [4]int64{} {
				calls[call.Name] = call.Requests
			}
			if call.Duration.Count != call.Requests[counters.WebOK] {
				t.Errorf("%s: %d times for %v", call.Name, call.Duration.Count, call.Requests)
			}
		}
		// In the order ok, refused, failed, aborted.
		if want := map[string][4]int64{
			"PUT /word": {1, 2, 0, 0}, "GET /broken": {0, 0, 2, 0}, "GET /held": {0, 0, 0, 1}, "other": {0, 2, 0, 0},
		}; !maps.Equal(calls, want) {
			t.Errorf("calls %v, want %v", calls, want)
		}
		if got.Running != 0 {
			t.Errorf("%d requests still hold a place", got.Running)
		}
	})
}

type dialer = func(ctx context.Context, network, address string) (net.Conn, error)

// smallNetwork makes the fake network hold as little as a socket does.
func smallNetwork(dial dialer) dialer {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial(ctx, network, address)
		if err == nil {
			conn.(*tls.Conn).NetConn().(interface{ SetReadBufferSize(int) }).SetReadBufferSize(64 << 10)
		}
		return conn, err
	}
}
