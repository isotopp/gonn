package main

import (
	"runtime"
	"testing"
	"time"

	"gonn/internal/spool"
)

func lookupFrom(values map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		value, set := values[name]
		return value, set
	}
}

func TestRuntimeSettingsFromEnv(t *testing.T) {
	defaults := runtimeSettings{
		MaxSessions: 128, WriteBatch: 256, OutboundWindow: 256,
		Spool: spool.Options{SyncInterval: time.Second, SyncBytes: 64 << 20, Reserve: 64 << 20},
	}
	if got, err := runtimeSettingsFromEnv(lookupFrom(nil)); err != nil || got != defaults {
		t.Fatalf("defaults = %+v, %v; want %+v", got, err, defaults)
	}
	got, err := runtimeSettingsFromEnv(lookupFrom(map[string]string{
		threadsEnv: "6", ingestWorkersEnv: "40", maxSessionsEnv: "512", metadataReadersEnv: "3", writeBatchEnv: "64",
		outboundWindowEnv: "1024", syncIntervalEnv: "250ms", syncBytesEnv: "16MiB", spoolReserveEnv: "1GiB",
		storageMetricsIntervalEnv: "30s",
	}))
	want := runtimeSettings{
		Threads: 6, IngestWorkers: 40, MaxSessions: 512, MetadataReaders: 3, WriteBatch: 64, OutboundWindow: 1024,
		Spool:                  spool.Options{SyncInterval: 250 * time.Millisecond, SyncBytes: 16 << 20, Reserve: 1 << 30},
		StorageMetricsInterval: 30 * time.Second,
	}
	if err != nil || got != want {
		t.Fatalf("configured = %+v, %v; want %+v", got, err, want)
	}
	for _, bad := range []map[string]string{
		{threadsEnv: "0"}, {threadsEnv: "many"}, {ingestWorkersEnv: "0"}, {maxSessionsEnv: "-1"}, {metadataReadersEnv: ""},
		{writeBatchEnv: "1.5"}, {outboundWindowEnv: "0"}, {syncIntervalEnv: "0s"}, {syncIntervalEnv: "-1s"}, {syncIntervalEnv: "soon"},
		{syncBytesEnv: "0MiB"}, {syncBytesEnv: "64"}, {spoolReserveEnv: "lots"},
		{storageMetricsIntervalEnv: "0s"}, {storageMetricsIntervalEnv: "often"},
	} {
		if _, err := runtimeSettingsFromEnv(lookupFrom(bad)); err == nil {
			t.Errorf("runtimeSettingsFromEnv(%v) accepted an invalid value", bad)
		}
	}
}

func TestRuntimeSettingsApplySetsThreads(t *testing.T) {
	previous := runtime.GOMAXPROCS(0)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })

	applied := runtimeSettings{Threads: 3}.apply()
	if runtime.GOMAXPROCS(0) != 3 || applied.Threads != 3 || applied.MetadataReaders != 3 || applied.IngestWorkers != 24 {
		t.Fatalf("applied %+v with GOMAXPROCS %d; want 3 threads and readers, 24 ingest workers", applied, runtime.GOMAXPROCS(0))
	}
	applied = runtimeSettings{MetadataReaders: 2}.apply()
	if applied.Threads != 3 || applied.MetadataReaders != 2 {
		t.Fatalf("unset threads applied as %+v; want the current GOMAXPROCS and 2 readers", applied)
	}
}
