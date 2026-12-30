package site

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// siteYAMLKeys is the variable of each site.yaml key that existed before the
// settings table, by the naming rule of US-01: GONN_ and the key in upper
// case, with . and - turned into _. The nntp keys replaced the listener keys
// of the transit and reader services, which were among them.
// newerSiteKeys are the settings of the site configuration added after
// the settings table. Their zero value selects the default, so a site.yaml
// without them keeps it, and init writes them commented out.
var newerSiteKeys = map[string]string{
	"reader.max-sessions-per-account": "GONN_READER_MAX_SESSIONS_PER_ACCOUNT",
	"web.login-wait":                  "GONN_WEB_LOGIN_WAIT",
	"web.max-connections-per-address": "GONN_WEB_MAX_CONNECTIONS_PER_ADDRESS",
	"web.trusted-proxies":             "GONN_WEB_TRUSTED_PROXIES",
	"login.deadline":                  "GONN_LOGIN_DEADLINE",
	"mail.server":                     "GONN_MAIL_SERVER",
	"mail.username":                   "GONN_MAIL_USERNAME",
	"mail.password-file":              "GONN_MAIL_PASSWORD_FILE",
	"mail.from":                       "GONN_MAIL_FROM",
	"mail.timeout":                    "GONN_MAIL_TIMEOUT",
	"mail.ca-file":                    "GONN_MAIL_CA_FILE",
	"controls.check-signatures":       "GONN_CONTROLS_CHECK_SIGNATURES",
}

var siteYAMLKeys = map[string]string{
	"path-identity":                    "GONN_PATH_IDENTITY",
	"mail-complaints-to":               "GONN_MAIL_COMPLAINTS_TO",
	"nntp.enabled":                     "GONN_NNTP_ENABLED",
	"nntp.implicit-tls":                "GONN_NNTP_IMPLICIT_TLS",
	"nntp.starttls":                    "GONN_NNTP_STARTTLS",
	"reader.enabled":                   "GONN_READER_ENABLED",
	"reader.posts-per-hour":            "GONN_READER_POSTS_PER_HOUR",
	"reader.moderated-posts-per-hour":  "GONN_READER_MODERATED_POSTS_PER_HOUR",
	"web.enabled":                      "GONN_WEB_ENABLED",
	"web.address":                      "GONN_WEB_ADDRESS",
	"web.peers":                        "GONN_WEB_PEERS",
	"web.show-version":                 "GONN_WEB_SHOW_VERSION",
	"web.readers":                      "GONN_WEB_READERS",
	"web.admin":                        "GONN_WEB_ADMIN",
	"search.enabled":                   "GONN_SEARCH_ENABLED",
	"metrics.token-file":               "GONN_METRICS_TOKEN_FILE",
	"metrics.enabled":                  "GONN_METRICS_ENABLED",
	"metrics.address":                  "GONN_METRICS_ADDRESS",
	"articles.max-bytes":               "GONN_ARTICLES_MAX_BYTES",
	"articles.history-window":          "GONN_ARTICLES_HISTORY_WINDOW",
	"articles.expire-at":               "GONN_ARTICLES_EXPIRE_AT",
	"articles.crosspost-limit":         "GONN_ARTICLES_CROSSPOST_LIMIT",
	"articles.owner-withdrawal-window": "GONN_ARTICLES_OWNER_WITHDRAWAL_WINDOW",
	"articles.junk":                    "GONN_ARTICLES_JUNK",
	"articles.strict-cancels":          "GONN_ARTICLES_STRICT_CANCELS",
	"spam.exempt-moderated":            "GONN_SPAM_EXEMPT_MODERATED",
	"spam.crosspost":                   "GONN_SPAM_CROSSPOST",
	"spam.crosspost-limit":             "GONN_SPAM_CROSSPOST_LIMIT",
	"spam.binary":                      "GONN_SPAM_BINARY",
	"spam.binary-groups":               "GONN_SPAM_BINARY_GROUPS",
	"spam.body":                        "GONN_SPAM_BODY",
	"spam.body-limit":                  "GONN_SPAM_BODY_LIMIT",
	"spam.body-followup-limit":         "GONN_SPAM_BODY_FOLLOWUP_LIMIT",
	"spam.sender":                      "GONN_SPAM_SENDER",
	"spam.sender-limit":                "GONN_SPAM_SENDER_LIMIT",
	"spam.host":                        "GONN_SPAM_HOST",
	"spam.host-limit":                  "GONN_SPAM_HOST_LIMIT",
	"tls.certificate":                  "GONN_TLS_CERTIFICATE",
	"tls.key":                          "GONN_TLS_KEY",
}

// configKeys lists the dotted site.yaml key of every leaf of Config, read
// from its YAML tags.
func configKeys(prefix string, typ reflect.Type) []string {
	var keys []string
	for i := range typ.NumField() {
		field := typ.Field(i)
		name, options, _ := strings.Cut(field.Tag.Get("yaml"), ",")
		if strings.Contains(options, "inline") {
			keys = append(keys, configKeys(prefix, field.Type)...)
			continue
		}
		key := prefix + name
		if field.Type.Kind() == reflect.Struct && field.Type != reflect.TypeFor[Text]() {
			keys = append(keys, configKeys(key+".", field.Type)...)
			continue
		}
		keys = append(keys, key)
	}
	return keys
}

func TestEverySiteYAMLKeyOutsidePathsIsInTheTable(t *testing.T) {
	table := map[string]Setting{}
	for _, setting := range Settings() {
		table[setting.Key] = setting
	}
	keys := configKeys("", reflect.TypeFor[Config]())
	if len(keys) != len(table)+4 {
		t.Errorf("Config has %d keys; want the %d of the table and the 4 under paths", len(keys), len(table))
	}
	for _, key := range keys {
		_, ok := table[key]
		if strings.HasPrefix(key, "paths.") {
			if ok {
				t.Errorf("%s is in the table; paths stay in site.yaml only", key)
			}
			continue
		}
		if !ok {
			t.Errorf("site.yaml key %s is not in the table", key)
		}
	}
	for key, env := range siteYAMLKeys {
		setting, ok := table[key]
		if !ok {
			continue
		}
		if setting.Env != env {
			t.Errorf("%s has variable %s; want %s", key, setting.Env, env)
		}
		if setting.Flag() != "--"+key {
			t.Errorf("%s has flag %s; want --%s", key, setting.Flag(), key)
		}
		if !setting.Reload {
			t.Errorf("%s is restart-only; reload has always applied it", key)
		}
		if setting.Description == "" || strings.Contains(setting.Description, "\n") {
			t.Errorf("%s needs a one-line description, has %q", key, setting.Description)
		}
	}
}

// siteKeyValues are three valid values of each older site.yaml key, for
// site.yaml, the variable and the flag, as config show prints them.
var siteKeyValues = map[string][3]string{
	"path-identity":                    {"one.example", "two.example", "three.example"},
	"mail-complaints-to":               {"a@example.net", "b@example.net", "c@example.net"},
	"nntp.enabled":                     {"false", "true", "false"},
	"nntp.implicit-tls":                {"127.0.0.1:1001", "127.0.0.1:1002", "127.0.0.1:1003"},
	"nntp.starttls":                    {"localhost:1001", "[::1]:1002", "[::1]:1003"},
	"reader.enabled":                   {"true", "false", "true"},
	"reader.posts-per-hour":            {"7", "0", "9"},
	"reader.moderated-posts-per-hour":  {"7", "0", "9"},
	"web.enabled":                      {"true", "false", "true"},
	"web.address":                      {"127.0.0.1:1001", "127.0.0.1:1002", "127.0.0.1:1003"},
	"web.peers":                        {"false", "true", "false"},
	"web.show-version":                 {"false", "true", "false"},
	"web.readers":                      {"true", "false", "true"},
	"web.admin":                        {"true", "false", "true"},
	"web.login-wait":                   {"5s", "10s", "15s"},
	"reader.max-sessions-per-account":  {"7", "8", "9"},
	"web.max-connections-per-address":  {"7", "8", "9"},
	"web.trusted-proxies":              {"10.0.0.1", "10.0.0.0/8, ::1", "2001:db8::/32"},
	"search.enabled":                   {"false", "true", "false"},
	"metrics.token-file":               {"one", "two", "three"},
	"metrics.enabled":                  {"true", "false", "true"},
	"metrics.address":                  {"127.0.0.1:1001", "127.0.0.1:1002", "127.0.0.1:1003"},
	"articles.max-bytes":               {"1000", "2000", "3000"},
	"articles.history-window":          {"1h0m0s", "2h0m0s", "3h0m0s"},
	"articles.expire-at":               {"01:00", "02:00", "03:00"},
	"articles.crosspost-limit":         {"7", "8", "9"},
	"articles.owner-withdrawal-window": {"1h0m0s", "2h0m0s", "3h0m0s"},
	"articles.junk":                    {"true", "false", "true"},
	"articles.strict-cancels":          {"true", "false", "true"},
	"spam.exempt-moderated":            {"false", "true", "false"},
	"spam.crosspost":                   {"off", "drop", "off"},
	"spam.crosspost-limit":             {"7", "8", "9"},
	"spam.binary":                      {"off", "drop", "off"},
	"spam.binary-groups":               {"one.*", "two.*,!two.x", "three"},
	"spam.body":                        {"off", "drop", "off"},
	"spam.body-limit":                  {"7", "8", "9"},
	"spam.body-followup-limit":         {"7", "8", "9"},
	"spam.sender":                      {"off", "drop", "off"},
	"spam.sender-limit":                {"7", "8", "9"},
	"spam.host":                        {"off", "drop", "off"},
	"spam.host-limit":                  {"7", "8", "9"},
	"tls.certificate":                  {"one.pem", "two.pem", "three.pem"},
	"tls.key":                          {"one.key", "two.key", "three.key"},
	"login.deadline":                   {"5s", "10s", "15s"},
	"mail.server":                      {"one.example", "two.example:2587", "three.example"},
	"mail.username":                    {"one", "two", "three"},
	"mail.password-file":               {"one", "two", "three"},
	"mail.from":                        {"a@example.net", "b@example.net", "c@example.net"},
	"mail.timeout":                     {"5s", "10s", "15s"},
	"mail.ca-file":                     {"one.pem", "two.pem", "three.pem"},
	"controls.check-signatures":        {"false", "true", "false"},
}

// shownValue is key's value in cfg as config show prints it.
func shownValue(t *testing.T, cfg Config, key string) string {
	t.Helper()
	data, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var tree map[string]any
	if err := yaml.Unmarshal(data, &tree); err != nil {
		t.Fatal(err)
	}
	section, name, nested := strings.Cut(key, ".")
	if !nested {
		return fmt.Sprint(tree[section])
	}
	return fmt.Sprint(tree[section].(map[string]any)[name])
}

func TestAFlagOrVariableBeatsAnOlderSiteYAMLKey(t *testing.T) {
	for key, env := range siteYAMLKeys {
		values := siteKeyValues[key]
		file := configWith(t, key, values[0])
		before := file
		variable := lookupFrom(map[string]string{env: values[1]})
		flags := lookupFrom(map[string]string{key: values[2]})
		for _, source := range []struct {
			name       string
			env, flags Lookup
			want       string
		}{
			{"site.yaml", nil, nil, values[0]},
			{"variable over site.yaml", variable, nil, values[1]},
			{"flag over variable and site.yaml", variable, flags, values[2]},
		} {
			effective, err := Effective(file, source.flags, source.env)
			if err != nil {
				t.Fatalf("%s from %s: %v", key, source.name, err)
			}
			if got := shownValue(t, effective, key); got != source.want {
				t.Errorf("%s from %s = %s; want %s", key, source.name, got, source.want)
			}
		}
		if file != before || shownValue(t, file, key) != values[0] {
			t.Errorf("Effective changed the site.yaml configuration of %s", key)
		}
	}
}

func TestAnEmptyVariableClearsAnOptionalKey(t *testing.T) {
	file := configWith(t, "mail-complaints-to", "abuse@example.net")
	effective, err := Effective(file, nil, lookupFrom(map[string]string{"GONN_MAIL_COMPLAINTS_TO": "", "GONN_NNTP_STARTTLS": ""}))
	if err != nil || effective.MailComplaintsTo != "" || effective.NNTP.StartTLS != "" {
		t.Fatalf("empty variables gave %q, %q, %v; want both cleared", effective.MailComplaintsTo, effective.NNTP.StartTLS, err)
	}
}

func TestAnInvalidOlderKeyIsRefusedNamingItsSource(t *testing.T) {
	for key, env := range siteYAMLKeys {
		setting, _ := lookupSetting(key)
		if setting.Kind == String && setting.check == nil {
			continue // any text, such as a path
		}
		bad := lookupFrom(map[string]string{key: "bogus!", env: "bogus!"})
		for _, source := range []struct {
			flags, env Lookup
			want       string
		}{
			{bad, nil, "--" + key + " must"},
			{nil, bad, env + " must"},
		} {
			_, err := Effective(defaultConfig(), source.flags, source.env)
			if err == nil || !strings.HasPrefix(err.Error(), source.want) || !strings.Contains(err.Error(), `"bogus!"`) {
				t.Errorf("%s set to bogus!: %v; want an error naming %s and the value", key, err, source.want)
			}
		}
	}
}

// The exception is junk, which needs a buffer that init makes and an older site
// does not have.
func TestTheDefaultOfAnOlderKeyIsWhatInitWrites(t *testing.T) {
	if !defaultConfig().Articles.Junk || DefaultArticleSettings().Junk {
		t.Error("junk must be on for a new site, and off for a site.yaml without the key")
	}
	for key, env := range siteYAMLKeys {
		if key == "articles.junk" {
			continue
		}
		setting, _ := lookupSetting(key)
		effective, err := Effective(defaultConfig(), nil, lookupFrom(map[string]string{env: setting.Default}))
		if err != nil {
			t.Fatalf("%s=%q: %v", env, setting.Default, err)
		}
		if effective != defaultConfig() {
			t.Errorf("%s defaults to %q in the table; init writes %s", key, setting.Default, shownValue(t, defaultConfig(), key))
		}
	}
}

func TestEffectiveRefusesAnInvalidCombination(t *testing.T) {
	_, err := Effective(defaultConfig(), nil, lookupFrom(map[string]string{"GONN_WEB_ENABLED": "true", "GONN_WEB_ADDRESS": ""}))
	if err == nil || !strings.Contains(err.Error(), "web.address is required") {
		t.Fatalf("web enabled without an address: %v", err)
	}
}

func TestOverrideNamesTheSourceThatBeatsSiteYAML(t *testing.T) {
	env := lookupFrom(map[string]string{"GONN_ARTICLES_MAX_BYTES": "1000"})
	flags := lookupFrom(map[string]string{"sync.interval": "2s"})
	for key, want := range map[string]string{
		"articles.max-bytes":       "GONN_ARTICLES_MAX_BYTES",
		"sync.interval":            "--sync.interval",
		"articles.crosspost-limit": "",
		"paths.storage":            "",
	} {
		if got := Override(key, flags, env); got != want {
			t.Errorf("Override(%s) = %q; want %q", key, got, want)
		}
	}
}

func TestSetTakesEveryKeyThatReloadApplies(t *testing.T) {
	for _, setting := range Settings() {
		if !setting.Reload {
			continue
		}
		cfg := defaultConfig()
		value := siteKeyValues[setting.Key][1]
		if err := cfg.Set(setting.Key, value); err != nil {
			t.Errorf("Set(%s, %s): %v", setting.Key, value, err)
			continue
		}
		if got := shownValue(t, cfg, setting.Key); got != value {
			t.Errorf("after Set(%s, %s) the key is %s", setting.Key, value, got)
		}
	}
}

func TestSetRefusesKeysOutsideTheTableAndRestartOnlyKeys(t *testing.T) {
	for key, want := range map[string]string{
		"colour":                  `"colour" is not a setting`,
		"articles.max-byte":       `"articles.max-byte" is not a setting`,
		"paths.storage":           "paths.storage takes effect at a restart; edit site.yaml",
		"paths.nnrp":              "paths.nnrp takes effect at a restart; edit site.yaml",
		"sync.interval":           "sync.interval takes effect at a restart; edit site.yaml, or use GONN_SYNC_INTERVAL or --sync.interval",
		"transit.outbound-window": "transit.outbound-window takes effect at a restart",
	} {
		cfg := defaultConfig()
		if err := cfg.Set(key, "1s"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Set(%s) = %v; want it refused with %q", key, err, want)
		}
		if cfg != defaultConfig() {
			t.Errorf("refused Set(%s) changed the configuration", key)
		}
	}
}

func TestSetRefusesAnInvalidValueNamingTheKey(t *testing.T) {
	cfg := defaultConfig()
	for key, want := range map[string]string{
		"articles.max-bytes":      `articles.max-bytes must be a positive integer, not "big"`,
		"articles.history-window": `articles.history-window must be a positive duration such as 2160h, not "30d"`,
		"reader.enabled":          `reader.enabled must be true or false, not "yes"`,
		"nntp.implicit-tls":       `nntp.implicit-tls must be host:port`,
	} {
		value := map[string]string{"articles.max-bytes": "big", "articles.history-window": "30d", "reader.enabled": "yes", "nntp.implicit-tls": "invalid"}[key]
		if err := cfg.Set(key, value); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("Set(%s, %s) = %v; want %q", key, value, err, want)
		}
	}
	if err := cfg.Set("nntp.implicit-tls", ""); err != nil || cfg.NNTP.Implicit != "" {
		t.Errorf("Set(nntp.implicit-tls, \"\") = %v; want the listener turned off", err)
	}
}
