package adminapi

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/admins"
	"github.com/isotopp/gonn/internal/control"
)

type rotation struct {
	Password string `json:"password"`
}

// addRotate registers a call that changes the site, with a password in its input.
func (a *api) addRotate() {
	handle(a.service, "POST /readers/{name}/password", act("user.rotate", func(c *call, in rotation) []string {
		return []string{c.PathValue("name"), in.Password}
	}), unmarked("a test"))
}

const (
	rotatePath = "readers/alice/password"
	rotateBody = `{"password":"s3cret-word"}`
)

// A refusal has the words of the command. The cause of a fault is only in the log, and
// a password in it nowhere.
func TestRefusalsAndFaults(t *testing.T) {
	log := logged(t)
	testAlone(t, func(t *testing.T, a *api) {
		a.addRotate()
		cookie := a.session(a.identity("kris"))
		var err error
		a.act = func(control.Request) (control.Response, error) { return control.Response{Output: "alice\n"}, err }
		if got := a.expect(200, "", "POST", rotatePath, rotateBody, jsonType, cookie); got.body != `{"text":"alice\n"}`+"\n" {
			t.Errorf("an action with text: %s", got.body)
		}
		err = &control.Refusal{Words: `unknown reader "alice"`, Cause: errors.New("deep cause")}
		if got := a.expect(422, "refused", "POST", rotatePath, rotateBody, jsonType, cookie); !strings.Contains(got.body, `"text":"unknown reader \"alice\""`) {
			t.Errorf("a refusal: %s", got.body)
		}
		err = errors.Join(err, errors.New("open /var/lib/gonn/x: permission denied"))
		if got := a.expect(500, "internal", "POST", rotatePath, rotateBody, jsonType, cookie); strings.Contains(got.body, "gonn/x") || strings.Contains(got.body, "alice") {
			t.Errorf("a fault: %s", got.body)
		}
		err = errors.New("cannot store s3cret-word")
		a.expect(500, "internal", "POST", rotatePath, rotateBody, jsonType, cookie)
		err = context.Canceled
		a.expect(503, "unavailable", "POST", rotatePath, rotateBody, jsonType, cookie)
	})
	if text := log.String(); strings.Count(text, `level=ERROR msg="admin request failed" call="POST /admin/api/readers/{name}/password"`) != 2 ||
		!strings.Contains(text, "permission denied") || !strings.Contains(text, control.HiddenError) || strings.Contains(text, "s3cret-word") {
		t.Errorf("the log:\n%s", text)
	}
}

// A body that is still on its way when the interface is switched off, or the account
// loses its access, changes nothing.
func TestTheDoorIsCheckedAgainAfterTheBody(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.addRotate()
		kris := a.identity("kris")
		for _, c := range []struct {
			code   string
			change func()
		}{
			{"not_found", func() { a.service.Offer(false) }},
			{"no_session", func() { a.service.Offer(false); a.service.Offer(true) }},
			{"no_session", func() { a.publish(func(all admins.Accounts) { delete(all, "kris") }) }},
			{"read_only", func() {
				a.publish(func(all admins.Accounts) {
					one := all["kris"]
					one.Access = admins.ReadOnly
					all["kris"] = one
				})
			}},
		} {
			a.service.Offer(true)
			a.publish(nil)
			cookie := a.session(kris)
			body, upload := io.Pipe()
			done := make(chan reply)
			go func() {
				got, err := a.try(t.Context(), "POST", rotatePath, body, jsonType, cookie)
				if err != nil {
					t.Error(err)
				}
				done <- got
			}()
			_, _ = upload.Write([]byte(rotateBody[:5]))
			synctest.Wait()
			c.change()
			_, _ = upload.Write([]byte(rotateBody[5:]))
			_ = upload.Close()
			if got := <-done; got.code() != c.code {
				t.Errorf("%s; want %s", got.text(), c.code)
			}
		}
		if got := a.ran(); len(got) != 0 {
			t.Errorf("these ran: %v", got)
		}
	})
}

// An action goes on without its request, keeps its place until it is done, and Wait
// waits for it.
func TestAnActionOutlastsItsRequest(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.addRotate()
		cookie := a.session(a.identity("kris"))
		release := make(chan struct{})
		var finished atomic.Int32
		a.act = func(req control.Request) (control.Response, error) {
			if req.Action == "user.rotate" {
				<-release
				finished.Add(1)
			}
			return control.Response{}, nil
		}
		// The browser goes away.
		ctx, leave := context.WithCancel(t.Context())
		gone := make(chan error)
		go func() {
			_, err := a.try(ctx, "POST", rotatePath, strings.NewReader(rotateBody), jsonType, cookie)
			gone <- err
		}()
		synctest.Wait()
		leave()
		if err := <-gone; err == nil {
			t.Error("the request did not end")
		}
		synctest.Wait()
		if len(a.service.places) != 1 {
			t.Errorf("%d places are taken; want that of the action", len(a.service.places))
		}
		close(release)
		synctest.Wait()
		// The next one takes longer than a request waits.
		release = make(chan struct{})
		began := time.Now()
		a.expect(503, "still_running", "POST", rotatePath, rotateBody, jsonType, cookie)
		if took := time.Since(began); took != workTime {
			t.Errorf("the answer came after %s", took)
		}

		waited := make(chan struct{})
		go func() { a.service.Wait(); close(waited) }()
		synctest.Wait()
		select {
		case <-waited:
			t.Error("Wait did not wait")
		default:
		}
		close(release)
		<-waited
		if n := finished.Load(); n != 2 {
			t.Errorf("%d actions were finished", n)
		}
	})
}

func TestTheLimitOfRequestsAtOnce(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		cookie := a.session(a.identity("kris"))
		release := make(chan struct{})
		a.act = func(control.Request) (control.Response, error) { <-release; return control.Response{}, nil }
		done := make(chan int)
		for range maxAtOnce {
			go func() {
				got, _ := a.try(t.Context(), "GET", "stats", nil, cookie)
				done <- got.status
			}()
		}
		synctest.Wait()
		if got := a.expect(503, "busy", "GET", "site", "", cookie); got.header.Get("Retry-After") != "1" {
			t.Errorf("Retry-After: %q", got.header.Get("Retry-After"))
		}
		close(release)
		for range maxAtOnce {
			if status := <-done; status != 200 {
				t.Errorf("a request with a place got %d", status)
			}
		}
		a.expect(200, "", "GET", "site", "", cookie)
	})
}

// Read-only accounts cannot take all places, so they do not keep out who runs the site.
func TestReadOnlyAccountsLeavePlaces(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		full, readOnly := a.session(a.identity("kris")), a.session(a.identity("zoe"))
		release := make(chan struct{})
		a.act = func(control.Request) (control.Response, error) {
			<-release
			return control.Response{Data: []byte("{}")}, nil
		}
		done := make(chan int, maxAtOnce)
		for range maxAtOnce {
			go func() {
				got, _ := a.try(t.Context(), "GET", "stats", nil, readOnly)
				done <- got.status
			}()
			synctest.Wait() // One after the other, since the limit is not exact.
		}
		a.expect(503, "busy", "GET", "site", "", readOnly)
		a.expect(200, "", "GET", "site", "", full)
		close(release)
		statuses := map[int]int{}
		for range maxAtOnce {
			statuses[<-done]++
		}
		if statuses[200] != maxReadOnly || statuses[503] != maxAtOnce-maxReadOnly {
			t.Errorf("the answers: %v", statuses)
		}
	})
}

// A call runs only the actions it is registered with, and has the types of input that
// the package comment names.
func TestDoAndTheQuery(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		type input struct {
			Series []string `json:"series"`
			Step   int      `json:"step"`
			From   *string  `json:"from"`
		}
		handle(a.service, "GET /query", do(func(_ *call, in input) (any, error) { return in, nil }))
		handle(a.service, "GET /other", do(func(c *call, _ none) (any, error) { return c.run("stats") }))
		handle(a.service, "POST /nothing", do(func(*call, none) (any, error) { return nothing{}, nil }))
		cookie := a.session(a.identity("kris"))
		if got := a.expect(200, "", "GET", "query?series=a&series=b&step=5", "", cookie); got.body != `{"series":["a","b"],"step":5,"from":null}`+"\n" {
			t.Errorf("the query: %s", got.body)
		}
		a.expect(500, "internal", "GET", "other", "", cookie)
		a.expect(204, "", "POST", "nothing", "", cookie, jsonType)
		a.expect(204, "", "POST", "nothing", "{}", cookie, jsonType)
		a.expect(400, "bad_request", "POST", "nothing", "{} {}", cookie, jsonType)
		if got := a.ran(); len(got) != 0 {
			t.Errorf("these ran: %v", got)
		}
	})
}
