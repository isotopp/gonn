package adminapi

import (
	"encoding/json"
	"reflect"
	"testing"
	"testing/synctest"

	"github.com/isotopp/gonn/internal/control"
)

// addTexts lets the stand-in for the daemon have a moderators list and a message.
func (a *api) addTexts() {
	a.act = func(req control.Request) (control.Response, error) {
		switch req.Action {
		case "moderators.show":
			return control.Response{Data: json.RawMessage(`{"set":true,"text":"# ours\nlocal.*:news@example.net\n*:%s@moderators.isc.org\n","unloaded":false}`)}, nil
		case "motd.show":
			return control.Response{Data: json.RawMessage(`{"set":true,"text":"Maintenance on <b>Sunday</b>,\n  06:00 to 07:00 UTC.\n","unloaded":false}`)}, nil
		case "moderators.set":
			return control.Response{}, &control.Refusal{Words: "line 2 of the moderators list: want <patterns>:<address>", Line: 2}
		}
		return control.Response{Output: "done\n"}, nil
	}
}

func TestTheTextsOfTheSite(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.addTexts()
		cookie := a.session(a.identity("kris"))
		for path, example := range map[string]string{"moderators": "moderators.json", "motd": "motd.json"} {
			body := a.expect(200, "", "GET", path, "", cookie).body
			checkExample(t, example, []byte(body))
			var seen marked
			if err := json.Unmarshal([]byte(body), &seen); err != nil {
				t.Fatal(err)
			}
			a.expect(409, "changed", "PUT", path, `{"text":"x"}`, jsonType, cookie, markHeader("old"))
			a.expect(409, "changed", "POST", path+"/clear", "{}", jsonType, cookie, markHeader("old"))
			a.expect(200, "", "POST", path+"/clear", "{}", jsonType, cookie, markHeader(seen.Mark))
			if path == "motd" {
				a.expect(200, "", "PUT", path, `{"text":"x\ny\n"}`, jsonType, cookie, markHeader(seen.Mark))
				continue
			}
			got := a.expect(422, "refused", "PUT", path, `{"text":"a\nb\nc"}`, jsonType, cookie, markHeader(seen.Mark))
			checkExample(t, "moderators-refused.json", []byte(got.body))
		}
		a.expect(200, "", "POST", "moderators/address", `{"group":"local.a"}`, jsonType, cookie)
		a.expect(200, "", "POST", "moderators/address", `{"group":"local.a","text":""}`, jsonType, cookie)

		got := map[string][][]string{}
		for _, run := range a.ran() {
			got[run.Action] = append(got[run.Action], run.Args)
		}
		delete(got, "moderators.show")
		delete(got, "motd.show")
		if want := map[string][][]string{
			"moderators.set": {{"a\nb\nc"}}, "moderators.clear": {nil}, "motd.set": {{"x\ny\n"}}, "motd.clear": {nil},
			"moderators.address": {{"local.a"}, {"local.a", ""}},
		}; !reflect.DeepEqual(got, want) {
			t.Errorf("ran %q; want %q", got, want)
		}
	})
}

// The mail check goes to the address that somebody typed, or only logs in.
func TestTheMailCheckIsAJob(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		cookie := a.session(a.identity("kris"))
		for _, body := range []string{`{}`, `{"to":"operator@example.net"}`} {
			a.expect(200, "", "POST", "mail/check", body, jsonType, cookie)
			synctest.Wait()
		}
		want := []ran{{"kris", control.Request{Action: "mail.check"}}, {"kris", control.Request{Action: "mail.check", Args: []string{"operator@example.net"}}}}
		if got := a.ran(); !reflect.DeepEqual(got, want) {
			t.Errorf("ran %q; want %q", got, want)
		}
	})
}
