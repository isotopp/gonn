package readerapi_test

import (
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/readerapi"
)

// The answers to requests that no call takes, byte for byte.
func TestTheRefusalsOfTheFrame(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		for _, c := range []struct {
			name, method, path, contentType, body string
			status                                int
			code, text                            string
		}{
			{"nothing", "POST", sessionPath, "application/json", ` `, 400, "bad_request", `The body is not valid JSON.`},
			{"half", "POST", sessionPath, "application/json", `{"username":"alice"`, 400, "bad_request", `The body is not valid JSON.`},
			{"two values", "POST", sessionPath, "application/json", `{} {}`, 400, "bad_request", `The body has more than one JSON value.`},
			{"rubbish after it", "POST", sessionPath, "application/json", `{} x`, 400, "bad_request", `The body is not valid JSON.`},
			{"an unknown field", "POST", sessionPath, "application/json", `{"user":"alice"}`, 400, "bad_request", `The body has the unknown field \"user\".`},
			{"a wrong type", "POST", sessionPath, "application/json", `{"username":"alice","password":12345}`, 400, "bad_request", `The field \"password\" has the wrong type.`},
			{"no object", "POST", sessionPath, "application/json", `["alice"]`, 400, "bad_request", `The field \"\" has the wrong type.`},
			{"too much", "POST", sessionPath, "application/json", `{"username":"` + strings.Repeat("x", 16<<10) + `"}`, 413, "too_large", `The request is too large.`},
			{"too much after it", "POST", sessionPath, "application/json", `{}` + strings.Repeat(" ", 16<<10), 413, "too_large", `The request is too large.`},
			{"text", "POST", sessionPath, "text/plain", `{}`, 415, "not_json", `Content-Type must be application/json.`},
			{"no type", "POST", sessionPath, "", `{}`, 415, "not_json", `Content-Type must be application/json.`},
			{"no such call", "GET", readerapi.Prefix + "nothing", "", ``, 404, "not_found", `Not found.`},
			{"no such method", "PUT", sessionPath, "application/json", `{}`, 405, "wrong_method", `This address does not take that method.`},
		} {
			got := a.expect(c.status, c.code, c.method, c.path, c.body, "Content-Type: "+c.contentType)
			if want := `{"error":{"code":"` + c.code + `","text":"` + c.text + `"}}` + "\n"; got.body != want {
				t.Errorf("%s: %s; want %s", c.name, got.body, want)
			}
			if got.header.Get("Content-Type") != "application/json" {
				t.Errorf("%s: %v", c.name, got.header)
			}
		}
	})
}
