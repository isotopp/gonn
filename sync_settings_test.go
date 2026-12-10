package main

import (
	"testing"
	"time"

	"gonn/internal/spool"
)

func TestSpoolOptionsFromEnv(t *testing.T) {
	env := func(values map[string]string) func(string) (string, bool) {
		return func(name string) (string, bool) {
			value, set := values[name]
			return value, set
		}
	}
	defaults := spool.Options{SyncInterval: time.Second, SyncBytes: 64 << 20, Reserve: 64 << 20}
	if got, err := spoolOptionsFromEnv(env(nil)); err != nil || got != defaults {
		t.Fatalf("defaults = %+v, %v; want %+v", got, err, defaults)
	}
	got, err := spoolOptionsFromEnv(env(map[string]string{
		syncIntervalEnv: "250ms", syncBytesEnv: "16MiB", spoolReserveEnv: "1GiB",
	}))
	want := spool.Options{SyncInterval: 250 * time.Millisecond, SyncBytes: 16 << 20, Reserve: 1 << 30}
	if err != nil || got != want {
		t.Fatalf("configured = %+v, %v; want %+v", got, err, want)
	}
	for _, bad := range []map[string]string{
		{syncIntervalEnv: "0s"}, {syncIntervalEnv: "-1s"}, {syncIntervalEnv: "soon"},
		{syncBytesEnv: "0MiB"}, {syncBytesEnv: "64"}, {spoolReserveEnv: "lots"},
	} {
		if _, err := spoolOptionsFromEnv(env(bad)); err == nil {
			t.Errorf("spoolOptionsFromEnv(%v) accepted an invalid value", bad)
		}
	}
}
