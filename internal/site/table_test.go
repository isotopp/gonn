package site

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/spool"

	"go.yaml.in/yaml/v3"
)

// decisionOneKeys is the key of each variable-only setting, from decision 1
// of the operator-interface user stories, and of the runtime settings added
// since.
var decisionOneKeys = map[string]string{
	"GONN_THREADS":                        "concurrency.threads",
	"GONN_INGEST_WORKERS":                 "concurrency.ingest-workers",
	"GONN_MAX_SESSIONS":                   "concurrency.max-sessions",
	"GONN_WRITE_BATCH":                    "concurrency.write-batch",
	"GONN_OUTBOUND_WINDOW":                "transit.outbound-window",
	"GONN_SYNC_INTERVAL":                  "sync.interval",
	"GONN_SYNC_BYTES":                     "sync.bytes",
	"GONN_SPOOL_RESERVE":                  "sync.spool-reserve",
	"GONN_MIN_FREE":                       "disk.min-free",
	"GONN_METADATA_CHECK_AT_START":        "metadata.check-at-start",
	"GONN_ARTICLE_CACHE":                  "metadata.article-cache",
	"GONN_STORAGE_METRICS_INTERVAL":       "metrics.storage-interval",
	"GONN_MAX_PENDING_CONTROLS":           "controls.max-pending",
	"GONN_CHECKGROUPS_MAX_BYTES":          "controls.checkgroups-max-bytes",
	"GONN_CHECKGROUPS_MAX_LINES":          "controls.checkgroups-max-lines",
	"GONN_MAX_PENDING_CHECKGROUPS_BYTES":  "controls.max-pending-checkgroups-bytes",
	"GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS": "login.max-sessions-per-address",
	"GONN_LOGIN_WINDOW":                   "login.window",
	"GONN_LOGIN_DELAY_AFTER":              "login.delay-after",
	"GONN_LOGIN_MAX_DELAY":                "login.max-delay",
	"GONN_LOGIN_LOCKOUT_AFTER":            "login.lockout-after",
	"GONN_LOGIN_LOCKOUT":                  "login.lockout",
}

// runtimeSettings are the entries of the table for the settings of
// decision 1.
func runtimeSettings() []Setting {
	var settings []Setting
	for _, setting := range Settings() {
		if _, ok := decisionOneKeys[setting.Env]; ok {
			settings = append(settings, setting)
		}
	}
	return settings
}

func TestEverySettingHasKeyVariableAndFlag(t *testing.T) {
	settings := runtimeSettings()
	if len(settings) != len(decisionOneKeys) {
		t.Fatalf("the table has %d settings of decision 1; want %d", len(settings), len(decisionOneKeys))
	}
	if all := Settings(); len(all) != len(decisionOneKeys)+len(siteYAMLKeys)+len(newerSiteKeys) {
		t.Errorf("the table has %d settings; want the %d of decision 1, the %d older site.yaml keys and the %d newer ones", len(all), len(decisionOneKeys), len(siteYAMLKeys), len(newerSiteKeys))
	}
	seen := map[string]bool{}
	for _, setting := range settings {
		if want, ok := decisionOneKeys[setting.Env]; !ok || setting.Key != want {
			t.Errorf("%s has key %q; want %q", setting.Env, setting.Key, want)
		}
		if seen[setting.Key] {
			t.Errorf("key %s appears twice", setting.Key)
		}
		seen[setting.Key] = true
		if setting.Flag() != "--"+setting.Key {
			t.Errorf("%s has flag %q; want --%s", setting.Key, setting.Flag(), setting.Key)
		}
		if setting.Description == "" || strings.Contains(setting.Description, "\n") {
			t.Errorf("%s needs a one-line description, has %q", setting.Key, setting.Description)
		}
		if setting.Reload {
			t.Errorf("%s is marked reloadable; decision 2 makes every one restart-only", setting.Key)
		}
	}
}

// sourceValues are three valid values of each kind, for site.yaml, the
// variable and the flag, and how Value prints each.
var sourceValues = map[Kind]struct{ given, printed [3]string }{
	Count:       {[3]string{"7", "8", "9"}, [3]string{"7", "8", "9"}},
	CountOrZero: {[3]string{"7", "8", "9"}, [3]string{"7", "8", "9"}},
	Duration:    {[3]string{"2s", "3s", "4s"}, [3]string{"2s", "3s", "4s"}},
	Size:        {[3]string{"2MiB", "3MiB", "4MiB"}, [3]string{"2097152", "3145728", "4194304"}},
	SizeOrZero:  {[3]string{"2MiB", "3MiB", "4MiB"}, [3]string{"2097152", "3145728", "4194304"}},
	Bool:        {[3]string{"false", "true", "false"}, [3]string{"false", "true", "false"}},
}

// configWith returns the configuration of a new site with key set to value
// in site.yaml.
func configWith(t *testing.T, key, value string) Config {
	t.Helper()
	section, name, nested := strings.Cut(key, ".")
	cfg := defaultConfig()
	text := section + ": " + value + "\n"
	if nested {
		text = section + ":\n    " + name + ": " + value + "\n"
	}
	if err := yaml.Unmarshal([]byte(text), &cfg); err != nil {
		t.Fatalf("site.yaml with %s: %s: %v", key, value, err)
	}
	return cfg
}

func TestFlagBeatsVariableBeatsSiteYAMLBeatsDefault(t *testing.T) {
	for _, setting := range runtimeSettings() {
		values := sourceValues[setting.Kind]
		cfg := configWith(t, setting.Key, values.given[0])
		env := lookupFrom(map[string]string{setting.Env: values.given[1]})
		flags := lookupFrom(map[string]string{setting.Key: values.given[2]})
		for _, source := range []struct {
			name       string
			cfg        Config
			env, flags Lookup
			want       string
		}{
			{"site.yaml", cfg, nil, nil, values.printed[0]},
			{"variable over site.yaml", cfg, env, nil, values.printed[1]},
			{"variable alone", defaultConfig(), env, nil, values.printed[1]},
			{"flag over variable and site.yaml", cfg, env, flags, values.printed[2]},
			{"flag alone", defaultConfig(), nil, flags, values.printed[2]},
		} {
			settings, err := RuntimeFrom(source.cfg, source.flags, source.env)
			if err != nil {
				t.Fatalf("%s from %s: %v", setting.Key, source.name, err)
			}
			if got := fmt.Sprint(setting.Value(settings)); got != source.want {
				t.Errorf("%s from %s = %s; want %s", setting.Key, source.name, got, source.want)
			}
		}
		if setting.Default == "" {
			continue
		}
		defaults, err := RuntimeFrom(defaultConfig(), nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		explicit, err := RuntimeFrom(defaultConfig(), nil, lookupFrom(map[string]string{setting.Env: setting.Default}))
		if err != nil {
			t.Fatalf("%s=%s: %v", setting.Env, setting.Default, err)
		}
		if got, want := fmt.Sprint(setting.Value(defaults)), fmt.Sprint(setting.Value(explicit)); got != want {
			t.Errorf("%s defaults to %s; the table says %s (%s)", setting.Key, got, setting.Default, want)
		}
	}
}

func TestAnInvalidValueIsRefusedNamingItsSource(t *testing.T) {
	for _, setting := range runtimeSettings() {
		bad := lookupFrom(map[string]string{setting.Key: "bogus", setting.Env: "bogus"})
		for _, source := range []struct {
			cfg        Config
			flags, env Lookup
			want       string
		}{
			{defaultConfig(), bad, nil, setting.Flag() + " must"},
			{defaultConfig(), nil, bad, setting.Env},
			{configWith(t, setting.Key, "bogus"), nil, nil, setting.Key + " in site.yaml"},
		} {
			_, err := RuntimeFrom(source.cfg, source.flags, source.env)
			if err == nil || !strings.HasPrefix(err.Error(), source.want) || !strings.Contains(err.Error(), `"bogus"`) {
				t.Errorf("%s set to bogus: %v; want an error naming %s and the value", setting.Key, err, source.want)
			}
		}
		// site.Read refuses the file, so neither start nor reload takes it.
		dir := t.TempDir()
		data, err := yaml.Marshal(configWith(t, setting.Key, "bogus"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, File), data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(dir); err == nil || !strings.Contains(err.Error(), File+": "+setting.Key+" ") {
			t.Errorf("Read of site.yaml with %s: bogus = %v; want it refused, naming the key", setting.Key, err)
		}
	}
}

func TestAValidLowerSourceDoesNotHideAnInvalidHigherOne(t *testing.T) {
	cfg := configWith(t, "sync.interval", "2s")
	if _, err := RuntimeFrom(cfg, nil, lookupFrom(map[string]string{"GONN_SYNC_INTERVAL": "0s"})); err == nil {
		t.Fatal("GONN_SYNC_INTERVAL=0s accepted over a valid site.yaml value")
	}
}

// everyRuntimeKey sets every runtime setting in site.yaml.
const everyRuntimeKey = `
concurrency:
    threads: 6
    ingest-workers: 40
    max-sessions: 512
    write-batch: 64
sync:
    interval: 250ms
    bytes: 16MiB
    spool-reserve: 1GiB
metadata:
    check-at-start: false
    article-cache: 96MiB
disk:
    min-free: 0
controls:
    max-pending: 25
    checkgroups-max-bytes: 2MiB
    checkgroups-max-lines: 30000
    max-pending-checkgroups-bytes: 1GiB
login:
    max-sessions-per-address: 16
    window: 1h
    delay-after: 3
    max-delay: 1m
    lockout-after: 0
    lockout: 2h
`

// writeRuntimeSite writes a site.yaml of a new site with extra appended, and
// with the keys of the transit and metrics sections given.
func writeRuntimeSite(t *testing.T, transit, metrics, extra string) string {
	t.Helper()
	dir := t.TempDir()
	data := `version: 3
path-identity: gonn
nntp:
    enabled: true
    implicit-tls: 127.0.0.1:1563
transit:
` + transit + `metrics:
    enabled: false
    address: 127.0.0.1:9564
` + metrics + `tls:
    certificate: tls/cert.pem
    key: tls/key.pem
paths:
    storage: storage
    peers: peers
    nnrp: nnrp
    control-socket: run/control.sock
` + extra
	if err := os.WriteFile(filepath.Join(dir, File), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSiteYAMLSetsEveryRuntimeSetting(t *testing.T) {
	dir := writeRuntimeSite(t, "    outbound-window: 1024\n", "    storage-interval: 30s\n", everyRuntimeKey)
	cfg, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := RuntimeFrom(cfg, nil, nil)
	want := Runtime{
		Threads: 6, IngestWorkers: 40, MaxSessions: 512, WriteBatch: 64, OutboundWindow: 1024,
		Spool:                  spool.Options{SyncInterval: 250 * time.Millisecond, SyncBytes: 16 << 20, Reserve: 1 << 30},
		StorageMetricsInterval: 30 * time.Second,
		MinFree:                0,
		Login:                  loginguard.Options{Window: time.Hour, DelayAfter: 3, MaxDelay: time.Minute, LockoutAfter: 0, Lockout: 2 * time.Hour},
		MaxPendingControls:     25,
		CheckgroupsMaxBytes:    2 << 20, CheckgroupsMaxLines: 30000, MaxPendingCheckgroupsBytes: 1 << 30,
		MaxLoginSessionsPerAddress: 16,
		ArticleCache:               96 << 20,
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("settings from site.yaml = %+v, %v; want %+v", got, err, want)
	}

	// Saving the configuration, as config set does, keeps the keys as
	// written.
	data, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"    threads: 6\n", "    outbound-window: 1024\n", "    storage-interval: 30s\n", "    min-free: 0\n", "    bytes: 16MiB\n"} {
		if !strings.Contains(string(data), line) {
			t.Errorf("saved site.yaml lacks %q:\n%s", line, data)
		}
	}
}

func TestASiteWithoutRuntimeKeysKeepsTheDefaults(t *testing.T) {
	cfg, err := Read(writeRuntimeSite(t, "", "", ""))
	if err != nil {
		t.Fatal(err)
	}
	got, err := RuntimeFrom(cfg, nil, nil)
	if want, _ := RuntimeFrom(Config{}, nil, nil); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("settings of a site without runtime keys = %+v, %v; want the defaults %+v", got, err, want)
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"concurrency", "sync", "disk", "max-pending", "login", "outbound-window", "storage-interval"} {
		if strings.Contains(string(data), key+":") {
			t.Errorf("saving a site without runtime keys added %s:\n%s", key, data)
		}
	}
}

func TestUnknownRuntimeKeysAreRefused(t *testing.T) {
	for name, dir := range map[string]string{
		"concurrency.thread":           writeRuntimeSite(t, "", "", "concurrency:\n    thread: 6\n"),
		"login.window as a list":       writeRuntimeSite(t, "", "", "login:\n    window: [1h]\n"),
		"concurrency.metadata-readers": writeRuntimeSite(t, "", "", "concurrency:\n    metadata-readers: 8\n"),
		"reader.outbound-window":       writeRuntimeSite(t, "", "", "reader:\n    outbound-window: 8\n"),
		"metrics.storage-intrval":      writeRuntimeSite(t, "", "    storage-intrval: 1m\n", ""),
	} {
		if _, err := Read(dir); err == nil {
			t.Errorf("site.yaml with %s accepted", name)
		}
	}
}

func TestTheRuntimeSettingsLogLineKeepsItsNames(t *testing.T) {
	settings, err := RuntimeFrom(Config{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	settings.Threads, settings.IngestWorkers, settings.ArticleCache = 8, 64, 256<<20
	var line strings.Builder
	logger := slog.New(slog.NewTextHandler(&line, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}}))
	logger.Info("runtime settings", settings.LogArgs()...)
	// The line in docs/reference/environment.md, from before the settings
	// table; the doc must still show it.
	want := `level=INFO msg="runtime settings" threads=8 ingest-workers=64 max-sessions=256 max-login-sessions-per-address=8 write-batch=256 outbound-window=256 sync-interval=1s sync-bytes=67108864 spool-reserve=67108864 storage-metrics-interval=1m0s min-free=1073741824 metadata-check-at-start=true article-cache=268435456 login-window=10m0s login-delay-after=5 login-max-delay=30s login-lockout-after=20 login-lockout=15m0s max-pending-controls=10000 checkgroups-max-bytes=1048576 checkgroups-max-lines=20000 max-pending-checkgroups-bytes=67108864` + "\n"
	if line.String() != want {
		t.Fatalf("log line\n%s\nwant\n%s", line.String(), want)
	}
	doc, err := os.ReadFile(environmentDoc)
	if err != nil {
		t.Fatal(err)
	}
	if documented := "INFO runtime settings " + strings.TrimPrefix(want, `level=INFO msg="runtime settings" `); !strings.Contains(string(doc), documented) {
		t.Errorf("%s does not show the line\n%s", environmentDoc, documented)
	}
}
