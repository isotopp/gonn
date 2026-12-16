package readerapi_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"gonn/internal/readerapi"
	"gonn/internal/userdb"
)

const settingsPath = readerapi.Prefix + "settings"

// The examples of PUT and GET /settings in docs/reference/reader-api.md.
const (
	changeExample   = `{"post-identity":{"name":"Alice Example","address":"alice@example.net"},"theme":"dark","old-setting":null}`
	settingsExample = `{"font-size":14,"post-identity":{"name":"Alice Example","address":"alice@example.net"},"theme":"dark"}` + "\n"
)

// A change sets the settings it names, removes those that are null, and
// keeps all others.
func TestChangeSettings(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		cookie := a.session()
		if got := a.expect(200, "", "GET", settingsPath, "", cookie); got.body != "{}\n" {
			t.Errorf("the settings of a new account: %s", got.body)
		}
		a.expect(204, "", "PUT", settingsPath, `{"font-size":14,"old-setting":[1,{"a":null}],"theme":"light"}`, cookie)
		a.expect(204, "", "PUT", settingsPath, changeExample, cookie)
		if got := a.expect(200, "", "GET", settingsPath, "", cookie); got.body != settingsExample {
			t.Errorf("GET /settings = %s; want %s", got.body, settingsExample)
		}
		if got := a.expect(200, "", "GET", sessionPath, "", cookie); !strings.Contains(got.body, `"postIdentity":{"name":"Alice Example","address":"alice@example.net"}`) {
			t.Errorf("the session has another identity: %s", got.body)
		}

		// Nothing of a refused change is kept.
		large := `{"theme":"blue","notes":"` + strings.Repeat("x", userdb.MaxSettingsSize) + `"}`
		a.expect(413, "too_large", "PUT", settingsPath, large, cookie)
		a.expect(400, "bad_request", "PUT", settingsPath, `{"theme":"blue","post-identity":{"name":"x","address":"x"}}`, cookie)
		a.expect(400, "bad_request", "PUT", settingsPath, `["theme"]`, cookie)
		if got := a.expect(200, "", "GET", settingsPath, "", cookie); got.body != settingsExample {
			t.Errorf("after refused changes: %s; want %s", got.body, settingsExample)
		}
		a.expect(204, "", "PUT", settingsPath, `{"post-identity":null}`, cookie)
		if got := a.expect(200, "", "GET", sessionPath, "", cookie); !strings.Contains(got.body, `"postIdentity":null`) {
			t.Errorf("the removed identity: %s", got.body)
		}
	})
}

// Posts get their From header from the identity, so gonn takes only one that
// cannot end the header or be read as something else.
func TestPostIdentities(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		cookie := a.session()
		put := func(value string) reply {
			return a.do("PUT", settingsPath, `{"post-identity":`+value+`}`, cookie)
		}
		identity := func(name, address string) string {
			value, err := json.Marshal(map[string]string{"name": name, "address": address})
			if err != nil {
				t.Fatal(err)
			}
			return string(value)
		}
		local, label := strings.Repeat("l", 64), strings.Repeat("d", 60)
		for _, good := range []string{
			identity("", "alice@example.net"),
			identity(`Älice "Al" <O'Neill>, 愛 👩‍💻`, "alice.o'neill+news@xn--bcher-kva.example"),
			identity(strings.Repeat("ä", 128), local+"@example.net"),
			identity("Alice", "alice@localhost"),
		} {
			if got := put(good); got.status != 204 {
				t.Errorf("%s: %s; want 204", good, got.text())
				continue
			}
			var want, have struct {
				Identity struct{ Name, Address string } `json:"post-identity"`
			}
			_ = json.Unmarshal([]byte(`{"post-identity":`+good+`}`), &want)
			if got := a.do("GET", settingsPath, "", cookie); json.Unmarshal([]byte(got.body), &have) != nil || have != want {
				t.Errorf("%s came back as %s", good, got.body)
			}
		}

		kept := a.do("GET", settingsPath, "", cookie).body
		bad := []string{
			`"alice@example.net"`, `[]`, `{"name":"Alice"}`, `{"name":"Alice","address":null}`,
			`{"name":1,"address":"alice@example.net"}`, `{"address":"alice@example.net","reply-to":"x"}`,
			identity(strings.Repeat("ä", 129), "alice@example.net"),
			identity("Alice", local+"l@example.net"),
			identity("Alice", "a@"+strings.Repeat(label+".", 4)+"example.net"),
			identity("Alice", "a@"+label+"dddd.net"),
		}
		for _, c := range []string{"\r\nApproved: yes", "\n", "\r", "\x00", "\t", "\x1b", "\x7f", "\u0085", " ", " "} {
			bad = append(bad, identity("Alice"+c, "alice@example.net"), identity("Alice", "alice"+c+"@example.net"), identity("Alice", "alice@example.net"+c))
		}
		for _, address := range []string{"", "alice", "@", "alice@", "@example.net", "a@b@example.net", "a b@example.net", "alice@exam ple.net",
			" alice@example.net", "<alice@example.net>", "Bob <bob@example.net>", "alice@example.net,bob@example.net", "alice@example.net (Bob)",
			`"alice"@example.net`, "alice@[192.0.2.1]", "älice@example.net", "alice@exämple.net", ".alice@example.net", "al..ice@example.net",
			"alice@example..net", "alice@example.net.", "alice@-example.net", "alice@example-.net"} {
			bad = append(bad, identity("Alice", address))
		}
		for _, value := range bad {
			if got := put(value); got.status != 400 || got.code(t) != "bad_request" {
				t.Errorf("%s: %s; want 400", value, got.text())
			}
		}
		if got := a.do("GET", settingsPath, "", cookie).body; got != kept {
			t.Errorf("after refused identities: %s; want %s", got, kept)
		}

		// What is stored has the two fields once and in valid UTF-8, however
		// it was sent.
		if got := put("{\"Address\":\"alice@example.net\",\"NAME\":\"b\",\"name\":\"\xff\"}"); got.status != 204 {
			t.Fatalf("other spellings: %s", got.text())
		}
		want := fmt.Sprintf(`{"post-identity":{"name":"%s","address":"alice@example.net"}}`+"\n", "�")
		if got := a.do("GET", settingsPath, "", cookie).body; got != want {
			t.Errorf("stored as %s; want %s", got, want)
		}
	})
}
