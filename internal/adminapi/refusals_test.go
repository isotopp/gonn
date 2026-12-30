package adminapi

import (
	"strings"
	"testing"
)

// The answers to requests that no call takes, byte for byte.
func TestTheRefusalsOfTheFrame(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		for _, c := range []struct {
			name, method, path, contentType, body string
			status                                int
			code, text                            string
		}{
			{"nothing", "POST", "session", "application/json", ` `, 400, "bad_request", `The body is not valid JSON.`},
			{"half", "POST", "session", "application/json", `{"name":"kris"`, 400, "bad_request", `The body is not valid JSON.`},
			{"two values", "POST", "session", "application/json", `{} {}`, 400, "bad_request", `The body has more than one JSON value.`},
			{"rubbish after it", "POST", "session", "application/json", `{} x`, 400, "bad_request", `The body is not valid JSON.`},
			{"an unknown field", "POST", "session", "application/json", `{"user":"kris"}`, 400, "bad_request", `The body has the unknown field \"user\".`},
			{"a wrong type", "POST", "session", "application/json", `{"name":"kris","password":12345}`, 400, "bad_request", `The field \"password\" has the wrong type.`},
			{"no object", "POST", "session", "application/json", `["kris"]`, 400, "bad_request", `The field \"\" has the wrong type.`},
			{"too much", "POST", "session", "application/json", `{"name":"` + strings.Repeat("x", maxLogin) + `"}`, 413, "too_large", `The request is too large.`},
			{"too much after it", "POST", "session", "application/json", `{}` + strings.Repeat(" ", maxLogin), 413, "too_large", `The request is too large.`},
			{"text", "POST", "session", "text/plain", `{}`, 415, "not_json", `Content-Type must be application/json.`},
			{"no type", "POST", "session", "", `{}`, 415, "not_json", `Content-Type must be application/json.`},
			{"no such call", "GET", "nothing", "", ``, 404, "not_found", `Not found.`},
			{"no such method", "PUT", "session", "application/json", `{}`, 405, "wrong_method", `This address does not take that method.`},
		} {
			var headers []string
			if c.contentType != "" {
				headers = append(headers, "Content-Type: "+c.contentType)
			}
			got := a.expect(c.status, c.code, c.method, c.path, c.body, headers...)
			if want := `{"error":{"code":"` + c.code + `","text":"` + c.text + `"}}` + "\n"; got.body != want {
				t.Errorf("%s: %s; want %s", c.name, got.body, want)
			}
			if got.header.Get("Content-Type") != "application/json" {
				t.Errorf("%s: %v", c.name, got.header)
			}
		}
	})
}
