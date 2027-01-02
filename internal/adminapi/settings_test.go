package adminapi

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/site"
)

// shownSettings are those of the example: one of each kind, and each way in which a
// page has to say more than the value.
var shownSettings = []site.Origin{
	{Key: "path-identity", Value: "news.example.net", Source: site.FromSiteYAML},
	{Key: "nntp.enabled", Value: "true", Source: site.FromSiteYAML},
	{Key: "nntp.starttls", Value: "0.0.0.0:119", Source: site.FromSiteYAML},
	{Key: "reader.enabled", Value: "true", Source: site.FromSiteYAML},
	{Key: "reader.posts-per-hour", Value: "0", Source: site.FromDefault},
	{Key: "web.enabled", Value: "true", Source: site.FromSiteYAML},
	{Key: "web.address", Value: "0.0.0.0:8443", Source: site.FromSiteYAML},
	{Key: "web.admin", Value: "true", Source: site.FromSiteYAML},
	{Key: "web.login-wait", Value: "20s", Source: site.FromDefault},
	{Key: "web.trusted-proxies", Value: "", Source: site.FromDefault},
	{Key: "search.enabled", Value: "true", Source: site.FromSiteYAML},
	{Key: "metrics.token-file", Value: "tok-5up3r5ecr3t", Source: site.FromSiteYAML},
	{Key: "metrics.enabled", Value: "false", Source: site.FromDefault},
	{Key: "articles.max-bytes", Value: "200000", Source: site.FromEnv},
	{Key: "articles.history-window", Value: "240h0m0s", Source: site.FromDefault},
	{Key: "tls.certificate", Value: "tls/cert.pem", Source: site.FromDefault},
	{Key: "login.deadline", Value: "45s", Source: site.FromFlag},
	{Key: "mail.server", Value: "mail.example.net:587", Source: site.FromSiteYAML},
	{Key: "sync.interval", Value: "5s", Source: site.FromDefault},
	{Key: "sync.bytes", Value: "67108864", Source: site.FromDefault},
}

// addSettings lets the stand-in for the daemon answer as config.sources, config.set
// and reload do.
func (a *api) addSettings() {
	values := map[string]string{}
	given := func(name string) site.Lookup {
		return func(key string) (string, bool) { return "x", key == name }
	}
	waiting := map[string]string{"articles.max-bytes": "300000", "sync.interval": "3s", "metrics.token-file": "tok-an0ther"}
	running := site.Config{Paths: site.DataPaths{Storage: "/srv/gonn", Peers: "peers", NNRP: "nnrp", Control: "run/control.sock"}}
	file := running
	file.Paths.Storage = "/srv/news"
	a.act = func(req control.Request) (control.Response, error) {
		switch req.Action {
		case "config.sources":
			origins := make([]site.Origin, len(shownSettings))
			for i, origin := range shownSettings {
				if value, changed := values[origin.Key]; changed {
					origin.Value = value
				}
				origins[i] = origin
			}
			data, err := json.Marshal(map[string]any{
				"settings": site.States(origins, given("login.deadline"), given("GONN_ARTICLES_MAX_BYTES"), waiting),
				"paths":    site.PathStates(running, &file),
			})
			return control.Response{Data: data}, err
		case "config.set":
			if why := site.WebRefusal(req.Args[0]); why != "" {
				return control.Response{}, &control.Refusal{Words: why}
			}
			values[req.Args[0]] = req.Args[1]
			return control.Response{Output: "configuration changed\n"}, nil
		case "reload":
			return control.Response{Output: "reloaded\n"}, nil
		}
		return control.Response{}, errors.New("no " + req.Action)
	}
}

// The example has every kind that a setting can have in use, so that the app is tested
// with each.
func TestTheExampleOfTheSettings(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.addSettings()
		got := a.expect(200, "", "GET", "settings", "", a.session(a.identity("kris"))).body
		checkExample(t, "settings.json", []byte(got))
		if strings.Contains(got, "tok-") {
			t.Error("the answer has what stands for a secret")
		}
		shown := map[string]bool{}
		for _, setting := range site.Settings() {
			for _, origin := range shownSettings {
				if origin.Key == setting.Key {
					shown[setting.Kind.String()] = true
				}
			}
		}
		for _, setting := range site.Settings() {
			if kind := setting.Kind.String(); !shown[kind] && setting.Web == site.WebMay {
				t.Errorf("no setting of the example is a %s, as %s", kind, setting.Key)
			}
		}
	})
}

func TestChangingASetting(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.addSettings()
		kris := a.session(a.identity("kris"))
		var before, after marked
		read := func(into *marked) {
			t.Helper()
			if err := json.Unmarshal([]byte(a.expect(200, "", "GET", "settings/web.login-wait", "", kris).body), into); err != nil {
				t.Fatal(err)
			}
		}
		read(&before)
		mark := MarkHeader + ": " + before.Mark
		a.expect(200, "", "PUT", "settings/web.login-wait", `{"value":"30s"}`, kris, jsonType, mark)
		read(&after)
		if after.Mark == before.Mark || !strings.Contains(string(after.State), `"value":"30s"`) {
			t.Errorf("%s, then %s", before.State, after.State)
		}
		a.expect(409, "changed", "PUT", "settings/web.login-wait", `{"value":"1s"}`, kris, jsonType, mark)
		a.expect(404, "not_found", "GET", "settings/no.such", "", kris)
		a.expect(200, "", "POST", "reload", "{}", kris, jsonType)

		var changes []ran
		for _, one := range a.ran() {
			if one.Action != "config.sources" {
				changes = append(changes, one)
			}
		}
		want := []ran{
			{"kris", control.Request{Action: "config.set", Args: []string{"web.login-wait", "30s"}}},
			{"kris", control.Request{Action: "reload"}},
		}
		if !reflect.DeepEqual(changes, want) {
			t.Errorf("ran %v; want %v", changes, want)
		}
	})
}

func TestTheExampleOfWhoIsConnected(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.session(a.identity("zoe"))
		got := a.expect(200, "", "GET", "connected", "", a.session(a.identity("kris")))
		checkExample(t, "connected.json", []byte(got.body))
	})
}
