package site

import (
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/spool"
)

func lookupFrom(values map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		value, set := values[name]
		return value, set
	}
}

func TestRuntimeSettingsFromVariables(t *testing.T) {
	defaults := Runtime{
		MaxSessions: 256, WriteBatch: 256, OutboundWindow: 256,
		Spool:   spool.Options{SyncInterval: time.Second, SyncBytes: 64 << 20, Reserve: 64 << 20},
		MinFree: 1 << 30,
		Login:   loginguard.DefaultOptions(),

		CheckMetadataAtStart: true,
	}
	if got, err := RuntimeFrom(Config{}, nil, lookupFrom(nil)); err != nil || !reflect.DeepEqual(got, defaults) {
		t.Fatalf("defaults = %+v, %v; want %+v", got, err, defaults)
	}
	got, err := RuntimeFrom(Config{}, nil, lookupFrom(map[string]string{
		"GONN_THREADS": "6", "GONN_INGEST_WORKERS": "40", "GONN_MAX_SESSIONS": "512", "GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS": "16", "GONN_WRITE_BATCH": "64",
		"GONN_OUTBOUND_WINDOW": "1024", "GONN_SYNC_INTERVAL": "250ms", "GONN_SYNC_BYTES": "16MiB", "GONN_SPOOL_RESERVE": "1GiB",
		"GONN_STORAGE_METRICS_INTERVAL": "30s", "GONN_MIN_FREE": "512MiB", "GONN_ARTICLE_CACHE": "2GiB",
	}))
	want := Runtime{
		Threads: 6, IngestWorkers: 40, MaxSessions: 512, WriteBatch: 64, OutboundWindow: 1024,
		Spool:                  spool.Options{SyncInterval: 250 * time.Millisecond, SyncBytes: 16 << 20, Reserve: 1 << 30},
		StorageMetricsInterval: 30 * time.Second,
		MinFree:                512 << 20,
		Login:                  loginguard.DefaultOptions(),

		MaxLoginSessionsPerAddress: 16,
		ArticleCache:               2 << 30,
		CheckMetadataAtStart:       true,
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("configured = %+v, %v; want %+v", got, err, want)
	}
	for _, bad := range []map[string]string{
		{"GONN_THREADS": "0"}, {"GONN_THREADS": "many"}, {"GONN_INGEST_WORKERS": "0"}, {"GONN_MAX_SESSIONS": "-1"}, {"GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS": "0"}, {"GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS": "eight"}, {"GONN_ARTICLE_CACHE": "0"},
		{"GONN_WRITE_BATCH": "1.5"}, {"GONN_OUTBOUND_WINDOW": "0"}, {"GONN_SYNC_INTERVAL": "0s"}, {"GONN_SYNC_INTERVAL": "-1s"}, {"GONN_SYNC_INTERVAL": "soon"},
		{"GONN_SYNC_BYTES": "0MiB"}, {"GONN_SYNC_BYTES": "64"}, {"GONN_SPOOL_RESERVE": "lots"},
		{"GONN_STORAGE_METRICS_INTERVAL": "0s"}, {"GONN_STORAGE_METRICS_INTERVAL": "often"},
		{"GONN_MIN_FREE": "lots"}, {"GONN_MIN_FREE": "64"}, {"GONN_MIN_FREE": "-1"}, {"GONN_MIN_FREE": "0MiB"}, {"GONN_MIN_FREE": ""},
	} {
		if _, err := RuntimeFrom(Config{}, nil, lookupFrom(bad)); err == nil {
			t.Errorf("RuntimeFrom with %v accepted an invalid value", bad)
		}
	}
}

func TestLoginSettingsFromVariables(t *testing.T) {
	got, err := RuntimeFrom(Config{}, nil, lookupFrom(nil))
	want := loginguard.Options{
		Window: 10 * time.Minute, DelayAfter: 5, MaxDelay: 30 * time.Second, LockoutAfter: 20, Lockout: 15 * time.Minute,
	}
	if err != nil || got.Login != want {
		t.Fatalf("default login settings = %+v, %v; want %+v", got.Login, err, want)
	}
	got, err = RuntimeFrom(Config{}, nil, lookupFrom(map[string]string{
		"GONN_LOGIN_WINDOW": "1h", "GONN_LOGIN_DELAY_AFTER": "3", "GONN_LOGIN_MAX_DELAY": "1m",
		"GONN_LOGIN_LOCKOUT_AFTER": "50", "GONN_LOGIN_LOCKOUT": "2h",
	}))
	want = loginguard.Options{Window: time.Hour, DelayAfter: 3, MaxDelay: time.Minute, LockoutAfter: 50, Lockout: 2 * time.Hour}
	if err != nil || got.Login != want {
		t.Fatalf("configured login settings = %+v, %v; want %+v", got.Login, err, want)
	}
	got, err = RuntimeFrom(Config{}, nil, lookupFrom(map[string]string{"GONN_LOGIN_LOCKOUT_AFTER": "0"}))
	if err != nil || got.Login.LockoutAfter != 0 {
		t.Fatalf("GONN_LOGIN_LOCKOUT_AFTER=0 gives %+v, %v; want the lockout off", got.Login, err)
	}
	for _, bad := range []map[string]string{
		{"GONN_LOGIN_WINDOW": "0s"}, {"GONN_LOGIN_WINDOW": "-1m"}, {"GONN_LOGIN_WINDOW": "long"},
		{"GONN_LOGIN_DELAY_AFTER": "0"}, {"GONN_LOGIN_DELAY_AFTER": "five"}, {"GONN_LOGIN_DELAY_AFTER": ""},
		{"GONN_LOGIN_MAX_DELAY": "0s"}, {"GONN_LOGIN_MAX_DELAY": "30"},
		{"GONN_LOGIN_LOCKOUT_AFTER": "-1"}, {"GONN_LOGIN_LOCKOUT_AFTER": "off"},
		{"GONN_LOGIN_LOCKOUT": "0s"}, {"GONN_LOGIN_LOCKOUT": "forever"},
	} {
		if _, err := RuntimeFrom(Config{}, nil, lookupFrom(bad)); err == nil {
			t.Errorf("RuntimeFrom with %v accepted an invalid value", bad)
		}
	}
}

func TestMinFreeTakesTheSizeSyntaxAndZeroTurnsTheCheckOff(t *testing.T) {
	for value, want := range map[string]int64{
		"1GB": 1 << 30, "1 GiB": 1 << 30, "2G": 2 << 30, "512MB": 512 << 20, "1.5GiB": 3 << 29, "0": 0,
	} {
		got, err := RuntimeFrom(Config{}, nil, lookupFrom(map[string]string{"GONN_MIN_FREE": value}))
		if err != nil || got.MinFree != want {
			t.Errorf("GONN_MIN_FREE=%q: MinFree %d, %v; want %d", value, got.MinFree, err, want)
		}
	}
}

func TestRuntimeSettingsApplySetsThreads(t *testing.T) {
	previous := runtime.GOMAXPROCS(0)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })

	applied := Runtime{Threads: 3}.Apply()
	if runtime.GOMAXPROCS(0) != 3 || applied.Threads != 3 || applied.ArticleCache != 256<<20 || applied.IngestWorkers != 24 {
		t.Fatalf("applied %+v with GOMAXPROCS %d; want 3 threads, 24 ingest workers and a cache of 256 MiB", applied, runtime.GOMAXPROCS(0))
	}
	applied = Runtime{ArticleCache: 1 << 20}.Apply()
	if applied.Threads != 3 || applied.ArticleCache != 1<<20 {
		t.Fatalf("unset threads applied as %+v; want the current GOMAXPROCS and the cache as set", applied)
	}
}

func TestMaxPendingControls(t *testing.T) {
	settings, err := RuntimeFrom(Config{}, nil, lookupFrom(nil))
	if err != nil || settings.PendingControlLimit() != 10000 {
		t.Fatalf("default limit = %d, %v; want 10000", settings.PendingControlLimit(), err)
	}
	settings, err = RuntimeFrom(Config{}, nil, lookupFrom(map[string]string{"GONN_MAX_PENDING_CONTROLS": "25"}))
	if err != nil || settings.MaxPendingControls != 25 || settings.PendingControlLimit() != 25 {
		t.Fatalf("configured limit = %+v, %v; want 25", settings, err)
	}
	for _, bad := range []string{"0", "-1", "many", ""} {
		if _, err := RuntimeFrom(Config{}, nil, lookupFrom(map[string]string{"GONN_MAX_PENDING_CONTROLS": bad})); err == nil {
			t.Errorf("GONN_MAX_PENDING_CONTROLS=%q accepted", bad)
		}
	}
}

func TestCheckgroupsLimits(t *testing.T) {
	settings, err := RuntimeFrom(Config{}, nil, lookupFrom(nil))
	if err != nil {
		t.Fatal(err)
	}
	if limits := settings.CheckgroupsLimits(); limits.Bytes != 1<<20 || limits.Lines != 20000 {
		t.Fatalf("default checkgroups limits = %+v; want 1 MiB and 20000 lines", limits)
	}
	if limit := settings.PendingCheckgroupsLimit(); limit != 64<<20 {
		t.Fatalf("default pending checkgroups limit = %d; want 64 MiB", limit)
	}
	settings, err = RuntimeFrom(Config{}, nil, lookupFrom(map[string]string{
		"GONN_CHECKGROUPS_MAX_BYTES":         "2MiB",
		"GONN_CHECKGROUPS_MAX_LINES":         "30000",
		"GONN_MAX_PENDING_CHECKGROUPS_BYTES": "1GiB",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if limits := settings.CheckgroupsLimits(); limits.Bytes != 2<<20 || limits.Lines != 30000 {
		t.Fatalf("configured checkgroups limits = %+v; want 2 MiB and 30000 lines", limits)
	}
	if limit := settings.PendingCheckgroupsLimit(); limit != 1<<30 {
		t.Fatalf("configured pending checkgroups limit = %d; want 1 GiB", limit)
	}
	for name, bads := range map[string][]string{
		"GONN_CHECKGROUPS_MAX_BYTES":         {"0", "-1KiB", "1024", "big", ""},
		"GONN_CHECKGROUPS_MAX_LINES":         {"0", "-1", "many", ""},
		"GONN_MAX_PENDING_CHECKGROUPS_BYTES": {"0", "-1KiB", "1024", "big", ""},
	} {
		for _, bad := range bads {
			if _, err := RuntimeFrom(Config{}, nil, lookupFrom(map[string]string{name: bad})); err == nil {
				t.Errorf("%s=%q accepted", name, bad)
			}
		}
	}
}

func TestLoginSessionsPerAddressDefaultsToEight(t *testing.T) {
	settings, err := RuntimeFrom(Config{}, nil, lookupFrom(nil))
	if err != nil || settings.LoginSessionsPerAddress() != 8 {
		t.Fatalf("LoginSessionsPerAddress() = %d, %v; want 8", settings.LoginSessionsPerAddress(), err)
	}
}
