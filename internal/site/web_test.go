package site

import (
	"maps"
	"reflect"
	"slices"
	"testing"
)

// refusedToTheWeb are the settings that take effect at once and that the web may still
// not change: those of ADR 0003 of the epic web-admin, and two that it did not think of,
// mail.from and web.trusted-proxies.
var refusedToTheWeb = map[string]WebRule{
	"controls.gpg":        WebNamesFile,
	"tls.certificate":     WebNamesFile,
	"tls.key":             WebNamesFile,
	"metrics.token-file":  WebNamesFile,
	"mail.password-file":  WebNamesFile,
	"mail.ca-file":        WebNamesFile,
	"mail.server":         WebGetsMailPassword,
	"mail.username":       WebGetsMailPassword,
	"mail.from":           WebSendsMail,
	"web.trusted-proxies": WebTrustsAddresses,
}

// Each setting says whether the web may change it. Which ones it may not is entered here
// too, so that a change of a mark is a decision.
func TestEachSettingSaysWhetherTheWebMayChangeIt(t *testing.T) {
	t.Parallel()
	refused := map[string]WebRule{}
	for _, setting := range Settings() {
		switch {
		case setting.Web == webUnsaid:
			t.Errorf("%s does not say whether the web may change it: set Web, in doubt not to WebMay (see WebRule)", setting.Key)
		case (setting.Web == WebAtRestart) != !setting.Reload:
			t.Errorf("%s has Reload %v and the mark %d", setting.Key, setting.Reload, setting.Web)
		case setting.Web != WebMay && setting.Reload:
			refused[setting.Key] = setting.Web
		}
		if (WebRefusal(setting.Key) == "") != (setting.Web == WebMay) {
			t.Errorf("%s: %q", setting.Key, WebRefusal(setting.Key))
		}
	}
	if !maps.Equal(refused, refusedToTheWeb) {
		t.Errorf("the web may not change %v; want %v", refused, refusedToTheWeb)
	}
	if webUnsaid.Refusal() == "" || WebRule(99).Refusal() == "" {
		t.Error("a mark that says nothing lets the web change the setting")
	}
}

func TestStates(t *testing.T) {
	t.Parallel()
	running := defaultConfig()
	running.Articles.MaxBytes = 200000
	env := lookupFrom(map[string]string{"GONN_ARTICLES_MAX_BYTES": "200000"})
	flags := lookupFrom(map[string]string{"metrics.token-file": "metrics.token"})
	keys := Keys{"path-identity": true, "articles.max-bytes": true}
	states := States(SiteSources(running, keys, flags, env), flags, env, map[string]string{"articles.max-bytes": "300000"})
	byKey := map[string]State{}
	for _, state := range states {
		byKey[state.Key] = state
	}
	if len(states) != len(siteTable) || states[0].Key != "path-identity" {
		t.Fatalf("%d states, the first %+v", len(states), states[0])
	}
	waiting := "300000"
	for _, want := range []State{
		{Key: "path-identity", Kind: "string", Default: "gonn", Value: "gonn", Source: "site.yaml", Change: "live", Web: true},
		{Key: "articles.max-bytes", Kind: "integer", Default: "131072", Value: "200000", Source: "env", SetBy: "GONN_ARTICLES_MAX_BYTES", Change: "live", Waiting: &waiting, Web: true},
		{Key: "tls.key", Kind: "string", Default: "tls/key.pem", Value: "tls/key.pem", Source: "default", Change: "reload", WebRefusal: WebNamesFile.Refusal()},
		{Key: "metrics.token-file", Kind: "string", Source: "flag", SetBy: "--metrics.token-file", Change: "live", Secret: true, WebRefusal: WebNamesFile.Refusal()},
	} {
		got := byKey[want.Key]
		if got.Description == "" {
			t.Errorf("%s has no description", want.Key)
		}
		got.Description = ""
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s is %+v; want %+v", want.Key, got, want)
		}
	}
}

// What waits is what a reload or a start would bring, and what a flag or a variable
// hides. Another way to write the same value is no change.
func TestWaiting(t *testing.T) {
	t.Parallel()
	running := defaultConfig()
	running.Sync.Bytes = "64MiB"
	running.Sync.Interval = "5s"
	running.Concurrency.Threads = "6"
	running.Articles.MaxBytes = 200000
	running.Articles.CrosspostLimit = 9
	file := defaultConfig()
	file.Sync.Bytes = "65536KiB"
	file.Sync.Interval = "3000ms"
	file.Disk.MinFree = "0"
	file.Articles.MaxBytes = 300000
	file.Web.Admin = true
	env := lookupFrom(map[string]string{"GONN_ARTICLES_MAX_BYTES": "200000", "GONN_ARTICLES_CROSSPOST_LIMIT": "9"})
	keys := Keys{"articles.max-bytes": true} // And not articles.crosspost-limit, which only the variable gives.

	got, err := Waiting(running, file, keys, nil, env)
	want := map[string]string{
		"articles.max-bytes": "300000", "web.admin": "true", "sync.interval": "3s", "disk.min-free": "0", "concurrency.threads": "default",
	}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("waiting %v, %v; want %v", got, err, want)
	}
	if got, err := Waiting(file, file, keys, nil, nil); err != nil || len(got) != 0 {
		t.Errorf("the same file waits: %v, %v", slices.Sorted(maps.Keys(got)), err)
	}
}

// Every key below paths is there, with what site.yaml has and gonn does not use.
func TestPathStates(t *testing.T) {
	t.Parallel()
	running := defaultConfig()
	file := running
	running.Paths.Storage, file.Paths.Storage = "/srv/gonn", "/srv/news"
	states := PathStates(running, &file)
	var keys []string
	fields := reflect.TypeFor[DataPaths]()
	for i := range fields.NumField() {
		keys = append(keys, "paths."+fields.Field(i).Tag.Get("yaml"))
	}
	for i, state := range states {
		if i >= len(keys) || state.Key != keys[i] || state.Default == "" || state.Value == "" || state.Web || state.WebRefusal == "" || state.Change != ChangeRestart {
			t.Errorf("%+v", state)
		}
		if waits := state.Waiting != nil; waits != (i == 0) || waits && *state.Waiting != "/srv/news" {
			t.Errorf("%s waits: %v", state.Key, waits)
		}
	}
	if len(states) != len(keys) || states[0].Value != "/srv/gonn" || PathStates(running, nil)[0].Waiting != nil {
		t.Errorf("%+v", states)
	}
}
