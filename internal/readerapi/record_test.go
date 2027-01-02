package readerapi_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/apirecord"
	"github.com/isotopp/gonn/internal/readerapi"
)

// TestTheCodeKeepsTheRecord compares the interface with what its version
// promises. The types of the calls say which fields there are, and requests
// that each leave one field out say which of them a client must send.
func TestTheCodeKeepsTheRecord(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		n.identify("Alice")
		n.file("<question@example.net>", openGroup, "Subject: Tea\n\nWhich tea?\n")
		own := n.post(request(0, nil))
		rule := fields{"effect": "hide", "field": "subject", "value": "Tea", "groups": "*", "expires": "2027-01-15T00:00:00Z"}
		// Each makes a request with all fields that is accepted, as often as
		// it is sent.
		turn := 0
		requests := map[string]func() (path string, body fields){
			"POST /session": func() (string, fields) { return "session", fields{"username": username, "password": secret} },
			"PUT /subscriptions": func() (string, fields) {
				// Only a list that differs from the present one needs the version.
				var present struct {
					Version string
					Groups  []struct{}
				}
				if err := json.Unmarshal([]byte(n.get(http.StatusOK, "", readerapi.Prefix+"groups").body), &present); err != nil {
					t.Fatal(err)
				}
				list := []string{openGroup, otherGroup}[:2-len(present.Groups)/2]
				return "subscriptions", fields{"version": present.Version, "groups": list}
			},
			"POST /marks": func() (string, fields) {
				return "marks", fields{"group": openGroup, "read": []int{1}, "unread": []int{2}, "selected": []int{1}, "later": []int{2}}
			},
			"PUT /settings": func() (string, fields) {
				return "settings", fields{"theme": "dark", "post-identity": map[string]any{"name": "Alice", "address": "alice@example.net"}}
			},
			"POST /articles": func() (string, fields) {
				return "articles", fields{"key": fmt.Sprintf("%022d", turn), "subject": "Tea", "text": "Green.",
					"answers": "<question@example.net>", "groups": []string{openGroup}, "followupTo": []string{openGroup}}
			},
			"POST /articles/cancel": func() (string, fields) { return "articles/cancel", fields{"messageId": own} },
			"POST /rules":           func() (string, fields) { return "rules", maps.Clone(rule) },
			"PUT /rules/{id}":       func() (string, fields) { return "rules/1", maps.Clone(rule) },
		}
		// send sends the request of a call, without the field at path.
		send := func(pattern, path string) reply {
			make, ok := requests[pattern]
			if !ok {
				t.Fatalf("%s takes a body. This test needs a request for it, with all fields.", pattern)
			}
			turn++
			to, body := make()
			if path != "" {
				names := strings.Split(strings.TrimPrefix(path, "."), ".")
				object := map[string]any(body)
				for _, name := range names[:len(names)-1] {
					object, _ = object[name].(map[string]any)
				}
				last := names[len(names)-1]
				if _, ok := object[last]; !ok {
					t.Errorf("the request for %s in this test needs the field %s", pattern, path)
				}
				delete(object, last)
			}
			text, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			method, _, _ := strings.Cut(pattern, " ")
			return n.do(method, readerapi.Prefix+to, string(text), n.cookie)
		}
		send("POST /rules", "") // PUT /rules/1 needs one.
		for pattern := range requests {
			if got := send(pattern, ""); got.status >= 300 {
				t.Fatalf("%s refuses the whole request of this test. Does it need a new field? %s", pattern, got.text())
			}
		}

		api := readerapi.New(readerapi.Options{Readers: n.core, Users: n.users, Logins: n.logins})
		code, err := readerapi.Promises(api, func(pattern, path string) bool {
			return send(pattern, path).status >= 300
		})
		if err != nil {
			t.Fatal(err)
		}
		problems, err := apirecord.Check("../apirecord/readers-v1.txt", code)
		if err != nil {
			t.Fatal(err)
		}
		for _, problem := range problems {
			t.Error(problem)
		}
	})
}
