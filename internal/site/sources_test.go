package site

import (
	"strconv"
	"testing"

	"github.com/isotopp/gonn/internal/submission"
)

// originOf finds key in origins.
func originOf(t *testing.T, origins []Origin, key string) Origin {
	t.Helper()
	for _, origin := range origins {
		if origin.Key == key {
			return origin
		}
	}
	t.Fatalf("no origin for %s in %v", key, origins)
	return Origin{}
}

// A site key that site.yaml holds comes from site.yaml even at its
// default value, and one it omits comes from the default, with the value
// in use rather than the one init writes (T-07 of the operator-interface
// epic).
func TestASiteKeyInSiteYAMLComesFromSiteYAMLEvenAtItsDefault(t *testing.T) {
	file, keys, err := ReadKeys(writeSite(t, minimalSite+"articles: {max-bytes: 131072}\nreader: {enabled: false}\n"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Effective(file, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	origins := SiteSources(cfg, keys, nil, nil)
	for _, want := range []Origin{
		{Key: "articles.max-bytes", Value: "131072", Source: FromSiteYAML},
		{Key: "reader.enabled", Value: "false", Source: FromSiteYAML},
		{Key: "tls.certificate", Value: "c.pem", Source: FromSiteYAML},
		{Key: "articles.crosspost-limit", Value: "5", Source: FromDefault},
		// The table's default for nntp.enabled is what init writes,
		// true; a site.yaml without the key runs with false.
		{Key: "nntp.enabled", Value: "false", Source: FromDefault},
		{Key: "mail-complaints-to", Value: "", Source: FromDefault},
	} {
		if got := originOf(t, origins, want.Key); got != want {
			t.Errorf("%s: got %+v; want %+v", want.Key, got, want)
		}
	}
	if len(origins) != len(siteTable) {
		t.Errorf("SiteSources gave %d settings; want the %d of the site configuration", len(origins), len(siteTable))
	}
}

// A duration or a count that init writes commented out is absent from most files,
// and its field is then zero; the value in use is the default, so that is shown.
func TestAnAbsentSettingShowsItsDefaultAsTheValueInUse(t *testing.T) {
	file, keys, err := ReadKeys(writeSite(t, minimalSite))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Effective(file, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	origins := SiteSources(cfg, keys, nil, nil)
	for _, want := range []Origin{
		{Key: "web.login-wait", Value: cfg.Web.LoginWaitTime().String(), Source: FromDefault},
		{Key: "reader.max-sessions-per-account", Value: strconv.Itoa(DefaultSessionsPerReader), Source: FromDefault},
		{Key: "web.max-connections-per-address", Value: strconv.Itoa(cfg.Web.ConnectionsPerAddress()), Source: FromDefault},
		{Key: "login.deadline", Value: cfg.Login.LoginDeadline().String(), Source: FromDefault},
		{Key: "mail.timeout", Value: submission.DefaultTimeout.String(), Source: FromDefault},
	} {
		if got := originOf(t, origins, want.Key); got != want {
			t.Errorf("%s: got %+v; want %+v", want.Key, got, want)
		}
	}
}

// A flag beats a variable, which beats site.yaml, for the source as for
// the value.
func TestAFlagOrVariableIsTheSourceOverSiteYAML(t *testing.T) {
	file, keys, err := ReadKeys(writeSite(t, minimalSite+"articles: {max-bytes: 200000, crosspost-limit: 7}\n"))
	if err != nil {
		t.Fatal(err)
	}
	flags := lookupFrom(map[string]string{"articles.max-bytes": "400000"})
	env := lookupFrom(map[string]string{"GONN_ARTICLES_MAX_BYTES": "300000", "GONN_ARTICLES_CROSSPOST_LIMIT": "9", "GONN_PATH_IDENTITY": "news.example"})
	cfg, err := Effective(file, flags, env)
	if err != nil {
		t.Fatal(err)
	}
	origins := SiteSources(cfg, keys, flags, env)
	for _, want := range []Origin{
		{Key: "articles.max-bytes", Value: "400000", Source: FromFlag},
		{Key: "articles.crosspost-limit", Value: "9", Source: FromEnv},
		{Key: "path-identity", Value: "news.example", Source: FromEnv},
	} {
		if got := originOf(t, origins, want.Key); got != want {
			t.Errorf("%s: got %+v; want %+v", want.Key, got, want)
		}
	}
}

// A runtime setting in site.yaml comes from site.yaml even at its default,
// and one it omits from the default, with the value in use.
func TestARuntimeSettingInSiteYAMLComesFromSiteYAMLEvenAtItsDefault(t *testing.T) {
	file, keys, err := ReadKeys(writeSite(t, minimalSite+"sync: {interval: 1s}\n"))
	if err != nil {
		t.Fatal(err)
	}
	env := lookupFrom(map[string]string{"GONN_WRITE_BATCH": "64"})
	flags := lookupFrom(map[string]string{"login.window": "20m"})
	settings, err := RuntimeFrom(file, flags, env)
	if err != nil {
		t.Fatal(err)
	}
	origins := RuntimeSources(settings, keys, flags, env)
	for _, want := range []Origin{
		{Key: "sync.interval", Value: "1s", Source: FromSiteYAML},
		{Key: "sync.bytes", Value: "67108864", Source: FromDefault},
		{Key: "concurrency.write-batch", Value: "64", Source: FromEnv},
		{Key: "login.window", Value: "20m0s", Source: FromFlag},
	} {
		if got := originOf(t, origins, want.Key); got != want {
			t.Errorf("%s: got %+v; want %+v", want.Key, got, want)
		}
	}
	if len(origins) != len(runtimeTable) {
		t.Errorf("RuntimeSources gave %d settings; want the %d runtime settings", len(origins), len(runtimeTable))
	}
}

// Once config set saves site.yaml, the file holds every key Config writes
// and the runtime settings it sets, so those come from site.yaml.
func TestKeysOfASavedConfigAreTheKeysTheFileThenHolds(t *testing.T) {
	file, _, err := ReadKeys(writeSite(t, minimalSite+"sync: {interval: 3s}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Set("articles.crosspost-limit", "5"); err != nil {
		t.Fatal(err)
	}
	keys, err := KeysOf(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"articles.crosspost-limit", "nntp.enabled", "path-identity", "sync.interval"} {
		if !keys.Has(key) {
			t.Errorf("KeysOf lacks %s: %v", key, keys)
		}
	}
	for _, key := range []string{"sync.bytes", "mail-complaints-to", "metrics.token-file"} {
		if keys.Has(key) {
			t.Errorf("KeysOf has %s, which the saved file omits", key)
		}
	}
}
