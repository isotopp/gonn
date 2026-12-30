package adminapi

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"gonn/internal/control"
)

// readers are the accounts of a stand-in for the daemon, with two actions of the real
// one. Its calls are what a page with readers would have.
type readers map[string]string // Each with its groups.

var readerKind = kind{name: "reader", actions: []string{"user.list"}, state: func(c *call, key string) (any, error) {
	data, err := c.run("user.list")
	if err != nil {
		return nil, err
	}
	var all map[string]json.RawMessage
	err = json.Unmarshal(data, &all)
	return all[key], err
}}

type groupsInput struct {
	Groups string `json:"groups"`
}

type severalInput struct {
	Readers []struct {
		Name string `json:"name"`
		Mark string `json:"mark"`
	} `json:"readers"`
}

func (a *api) addReaders(all readers) {
	a.act = func(req control.Request) (control.Response, error) {
		a.mu.Lock()
		defer a.mu.Unlock()
		switch req.Action {
		case "user.list":
			list := map[string]any{}
			for name, groups := range all {
				list[name] = map[string]string{"name": name, "groups": groups}
			}
			data, err := json.Marshal(list)
			return control.Response{Data: data}, err
		case "user.add", "user.groups":
			all[req.Args[0]] = req.Args[1]
		case "user.remove":
			delete(all, req.Args[0])
		}
		return control.Response{Output: "done\n"}, nil
	}
	a.registerReaders()
}

func (a *api) registerReaders() {
	arguments := func(c *call, in groupsInput) []string { return []string{c.PathValue("reader"), in.Groups} }
	handle(a.service, "GET /readers/{reader}", show(readerKind))
	handle(a.service, "POST /readers/{reader}", act("user.add", arguments), changes(readerKind))
	handle(a.service, "POST /readers/{reader}/groups", act("user.groups", arguments), changes(readerKind))
	handle(a.service, "POST /readers/remove", do(func(c *call, in severalInput) (any, error) {
		codes := []string{}
		for _, one := range in.Readers {
			err := c.check(one.Name, one.Mark)
			if err == nil {
				_, err = c.run("user.remove", one.Name)
			}
			code := "done"
			if refusal, ok := err.(*apiError); ok {
				code = refusal.code
			} else if err != nil {
				return nil, err
			}
			codes = append(codes, code)
		}
		return codes, nil
	}, "user.remove"), changesEach(readerKind))
}

func (a *api) reader(name, cookie string) marked {
	a.t.Helper()
	var got marked
	if err := json.Unmarshal([]byte(a.expect(200, "", "GET", "readers/"+name, "", cookie).body), &got); err != nil || got.Mark == "" {
		a.t.Fatal(got, err)
	}
	return got
}

func markHeader(mark string) string { return MarkHeader + ": " + mark }

// changed sends a change that must get 409, and returns the present state.
func (a *api) changed(path, body, mark, cookie string) marked {
	a.t.Helper()
	var got errorAnswer
	if err := json.Unmarshal([]byte(a.expect(409, "changed", "POST", path, body, jsonType, cookie, markHeader(mark)).body), &got); err != nil || got.Present == nil {
		a.t.Fatal(got, err)
	}
	return *got.Present
}

func TestAStaleViewChangesNothing(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		all := readers{"alice": "comp.*", "bob": "comp.*"}
		a.addReaders(all)
		one, two := a.session(a.identity("kris")), a.session(a.identity("kris"))
		const path = "readers/alice/groups"

		// Two browsers loaded the same thing.
		seen := a.reader("alice", one)
		if again := a.reader("alice", two); again.Mark != seen.Mark {
			t.Errorf("the marks of one state are %s and %s", seen.Mark, again.Mark)
		}
		a.expect(200, "", "POST", path, `{"groups":"sci.*"}`, jsonType, one, markHeader(seen.Mark))
		present := a.changed(path, `{"groups":"rec.*"}`, seen.Mark, two)
		if string(present.State) != `{"groups":"sci.*","name":"alice"}` || all["alice"] != "sci.*" {
			t.Errorf("present %s, and stored %s", present.State, all["alice"])
		}
		// Who has seen the new state can change it.
		if now := a.reader("alice", two); now.Mark != present.Mark {
			t.Errorf("409 has the mark %s; want %s", present.Mark, now.Mark)
		}
		a.expect(200, "", "POST", path, `{"groups":"rec.*"}`, jsonType, two, markHeader(present.Mark))

		// A command between loading and saving, and one that undoes it.
		seen = a.reader("alice", one)
		all["alice"] = "misc.*"
		a.changed(path, `{"groups":"sci.*"}`, seen.Mark, one)
		all["alice"] = "rec.*"
		a.expect(200, "", "POST", path, `{"groups":"comp.*"}`, jsonType, one, markHeader(seen.Mark))

		// The mark of one thing is not that of another.
		a.changed(path, `{"groups":"sci.*"}`, a.reader("bob", one).Mark, one)

		// What is gone, and what is there already.
		seen = a.reader("alice", one)
		delete(all, "alice")
		if gone := a.changed(path, `{"groups":"sci.*"}`, seen.Mark, one); gone.Mark != noMark || string(gone.State) != "null" {
			t.Errorf("gone: %+v", gone)
		}
		a.expect(404, "not_found", "GET", "readers/alice", "", one)
		a.expect(200, "", "POST", "readers/alice", `{"groups":"a.*"}`, jsonType, one, markHeader(noMark))
		if there := a.changed("readers/alice", `{"groups":"b.*"}`, noMark, two); there.Mark == noMark || all["alice"] != "a.*" {
			t.Errorf("there already: %+v", there)
		}

		if got := a.expect(400, "bad_request", "POST", path, `{"groups":"sci.*"}`, jsonType, one); !strings.Contains(got.body, MarkHeader) {
			t.Errorf("without a mark: %s", got.body)
		}
		if all["alice"] != "a.*" {
			t.Errorf("alice has %s", all["alice"])
		}
	})
}

// Each of several things has a mark of its own, and is decided by itself.
func TestSeveralThingsInOneCall(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		all := readers{"alice": "a.*", "bob": "b.*", "carol": "c.*"}
		a.addReaders(all)
		cookie := a.session(a.identity("kris"))
		body, _ := json.Marshal(map[string]any{"readers": []map[string]string{
			{"name": "alice", "mark": a.reader("alice", cookie).Mark}, {"name": "bob", "mark": "old"},
			{"name": "carol", "mark": a.reader("carol", cookie).Mark}, {"name": "carol"},
		}})
		got := a.expect(200, "", "POST", "readers/remove", string(body), jsonType, cookie)
		if got.body != `["done","changed","done","bad_request"]`+"\n" || len(all) != 1 || all["bob"] == "" {
			t.Errorf("%s, and left are %v", got.body, all)
		}
	})
}

// Of several things, a check counts for one action, so none is changed unchecked.
func TestAChangeNeedsItsCheck(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		all := readers{"alice": "a.*", "bob": "b.*"}
		a.addReaders(all)
		cookie := a.session(a.identity("kris"))
		mark := a.reader("alice", cookie).Mark
		remove := func(names ...string) func(*call, none) (any, error) {
			return func(c *call, _ none) (any, error) {
				err := c.check("alice", mark)
				for _, name := range names {
					if err == nil {
						_, err = c.run("user.remove", name)
					}
				}
				return nothing{}, err
			}
		}
		handle(a.service, "POST /forgotten", do(func(c *call, _ none) (any, error) { return c.run("user.remove", "bob") }, "user.remove"), changesEach(readerKind))
		handle(a.service, "POST /second", do(remove("alice", "bob"), "user.remove"), changesEach(readerKind))
		a.expect(500, "internal", "POST", "forgotten", "", jsonType, cookie)
		a.expect(500, "internal", "POST", "second", "", jsonType, cookie)
		if all["alice"] != "" || all["bob"] == "" {
			t.Errorf("left are %v", all)
		}
	})
}

// Check and action of one change are not mixed with those of another, also if its
// browser has gone. Nobody waits for ever.
func TestChangesRunOneAfterTheOther(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		all := readers{"alice": "a.*"}
		a.addReaders(all)
		handle(a.service, "POST /reload", act("reload", noArguments), unmarked("it changes no one thing"))
		cookie := a.session(a.identity("kris"))
		seen := a.reader("alice", cookie)
		release, act := make(chan struct{}), a.act
		a.act = func(req control.Request) (control.Response, error) {
			if req.Action == "user.groups" {
				<-release
			}
			return act(req)
		}
		send := func(groups string, codes chan<- string) {
			got, err := a.try(t.Context(), "POST", "readers/alice/groups", strings.NewReader(`{"groups":"`+groups+`"}`), jsonType, cookie, markHeader(seen.Mark))
			if err != nil {
				t.Error(err)
			}
			codes <- got.code()
		}
		first, second := make(chan string, 1), make(chan string, 1)
		go send("b.*", first)
		synctest.Wait()
		go send("c.*", second)
		synctest.Wait()
		if n := len(slices.DeleteFunc(slices.Clone(a.ran()), func(r ran) bool { return r.Action != "user.list" })); n != 2 {
			t.Errorf("the state was read %d times; want that of the page and of the first change", n)
		}
		a.expect(200, "", "GET", "stats", "", cookie)
		began := time.Now()
		if got := a.expect(503, "busy", "POST", "reload", "", jsonType, cookie); got.header.Get("Retry-After") == "" || time.Since(began) != turnWait {
			t.Errorf("after %s: %s", time.Since(began), got.text())
		}
		if code := <-second; code != "busy" {
			t.Errorf("the second change got %q", code)
		}
		go send("c.*", second)
		synctest.Wait()
		close(release)
		if one, two := <-first, <-second; one != "" || two != "changed" || all["alice"] != "b.*" {
			t.Errorf("the changes got %q and %q, and alice has %s", one, two, all["alice"])
		}
		a.expect(200, "", "POST", "reload", "", jsonType, cookie)
	})
}

// A state that cannot be read stops the change.
func TestAStateThatCannotBeRead(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.registerReaders()
		a.act = func(control.Request) (control.Response, error) { return control.Response{}, errors.New("no disk") }
		a.expect(500, "internal", "POST", "readers/alice/groups", `{"groups":"b.*"}`, jsonType, a.session(a.identity("kris")), markHeader("x"))
		if got := a.ran(); len(got) != 1 || got[0].Action != "user.list" {
			t.Errorf("these ran: %v", got)
		}
	})
}

func TestMarks(t *testing.T) {
	t.Parallel()
	type state struct {
		A string `json:"a"`
	}
	mark := func(name, key string, state any) string {
		got, err := kind{name: name}.mark(key, state)
		if err != nil {
			t.Fatal(err)
		}
		return got.Mark
	}
	first := mark("reader", "alice", state{"x"})
	if len(first) != 22 || first != mark("reader", "alice", json.RawMessage(`{ "a": "x" }`)) {
		t.Errorf("the same state has another mark than %s", first)
	}
	for _, other := range []string{
		mark("reader", "alice", state{"y"}), mark("reader", "bob", state{"x"}), mark("peer", "alice", state{"x"}),
	} {
		if other == first {
			t.Error("something else has the same mark")
		}
	}
	for _, gone := range []any{nil, json.RawMessage(nil), (*state)(nil)} {
		if got := mark("reader", "alice", gone); got != noMark {
			t.Errorf("no state has the mark %s", got)
		}
	}
}

// When the browser goes away, the change that has begun goes on, and no other begins.
func TestSeveralChangesEndWithTheirRequest(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		all := readers{"alice": "a.*", "bob": "b.*"}
		a.addReaders(all)
		cookie := a.session(a.identity("kris"))
		body, _ := json.Marshal(map[string]any{"readers": []map[string]string{
			{"name": "alice", "mark": a.reader("alice", cookie).Mark}, {"name": "bob", "mark": a.reader("bob", cookie).Mark},
		}})
		release, act := make(chan struct{}), a.act
		a.act = func(req control.Request) (control.Response, error) {
			if req.Action == "user.remove" {
				<-release
			}
			return act(req)
		}
		ctx, leave := context.WithCancel(t.Context())
		go func() { synctest.Wait(); leave() }()
		if _, err := a.try(ctx, "POST", "readers/remove", strings.NewReader(string(body)), jsonType, cookie); err == nil {
			t.Error("the request did not end")
		}
		synctest.Wait()
		close(release)
		a.service.Wait()
		if all["alice"] != "" || all["bob"] == "" {
			t.Errorf("left are %v", all)
		}
	})
}
