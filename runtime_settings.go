package main

import (
	"fmt"
	"runtime"
	"strconv"
	"time"

	"gonn/internal/metadata"
	"gonn/internal/queue"
	"gonn/internal/spool"
	"gonn/internal/sqlbatch"
)

// Environment variables that tune concurrency and syncing. They apply at
// daemon start.
const (
	threadsEnv         = "GONN_THREADS"
	ingestWorkersEnv   = "GONN_INGEST_WORKERS"
	maxSessionsEnv     = "GONN_MAX_SESSIONS"
	metadataReadersEnv = "GONN_METADATA_READERS"
	writeBatchEnv      = "GONN_WRITE_BATCH"
	syncIntervalEnv    = "GONN_SYNC_INTERVAL"
	syncBytesEnv       = "GONN_SYNC_BYTES"
	spoolReserveEnv    = "GONN_SPOOL_RESERVE"
	outboundWindowEnv  = "GONN_OUTBOUND_WINDOW"
)

// runtimeSettings are the effective values. A zero field selects the
// built-in default, so tests can construct a server without them.
type runtimeSettings struct {
	// Threads is the GOMAXPROCS value. Zero keeps Go's default, which
	// follows the CPU count and any container CPU limit.
	Threads int
	// IngestWorkers limits articles being filed at once across all transit
	// sessions. Filings mostly wait for the shared database transaction, so
	// the default is several per thread.
	IngestWorkers   int
	MaxSessions     int
	MetadataReaders int
	WriteBatch      int
	// OutboundWindow limits CHECKs outstanding on each streaming downstream
	// connection. Throughput over a link is at most this many articles per
	// round trip, and each one holds its article in memory until answered.
	OutboundWindow int
	Spool          spool.Options
}

// runtimeSettingsFromEnv returns the effective settings, with defaults for
// unset variables. Counts must be positive integers, an interval is a Go
// duration such as 500ms, and a size uses KiB, MiB, or GiB.
func runtimeSettingsFromEnv(lookup func(string) (string, bool)) (runtimeSettings, error) {
	settings := runtimeSettings{
		MaxSessions:    maxNNTPSessions,
		WriteBatch:     sqlbatch.DefaultSize,
		OutboundWindow: outboundStreamWindow,
		Spool: spool.Options{
			SyncInterval: spool.DefaultSyncInterval,
			SyncBytes:    spool.DefaultSyncBytes,
			Reserve:      spool.DefaultReserve,
		},
	}
	for _, count := range []struct {
		name   string
		target *int
	}{
		{threadsEnv, &settings.Threads},
		{ingestWorkersEnv, &settings.IngestWorkers},
		{maxSessionsEnv, &settings.MaxSessions},
		{metadataReadersEnv, &settings.MetadataReaders},
		{writeBatchEnv, &settings.WriteBatch},
		{outboundWindowEnv, &settings.OutboundWindow},
	} {
		value, set := lookup(count.name)
		if !set {
			continue
		}
		n, err := strconv.Atoi(value)
		if err != nil || n <= 0 {
			return runtimeSettings{}, fmt.Errorf("%s must be a positive integer, not %q", count.name, value)
		}
		*count.target = n
	}
	if value, set := lookup(syncIntervalEnv); set {
		interval, err := time.ParseDuration(value)
		if err != nil || interval <= 0 {
			return runtimeSettings{}, fmt.Errorf("%s must be a positive duration such as 1s, not %q", syncIntervalEnv, value)
		}
		settings.Spool.SyncInterval = interval
	}
	for _, size := range []struct {
		name   string
		target *int64
	}{{syncBytesEnv, &settings.Spool.SyncBytes}, {spoolReserveEnv, &settings.Spool.Reserve}} {
		value, set := lookup(size.name)
		if !set {
			continue
		}
		bytes, err := parseBufferCapacity(value)
		if err != nil {
			return runtimeSettings{}, fmt.Errorf("%s: %w", size.name, err)
		}
		*size.target = bytes
	}
	return settings, nil
}

// apply sets GOMAXPROCS when configured, and fills in the defaults that
// depend on it. It returns the settings to use.
func (s runtimeSettings) apply() runtimeSettings {
	if s.Threads > 0 {
		runtime.GOMAXPROCS(s.Threads)
	}
	s.Threads = runtime.GOMAXPROCS(0)
	if s.MetadataReaders == 0 {
		s.MetadataReaders = s.Threads
	}
	s.IngestWorkers = s.ingestWorkers()
	return s
}

func (s runtimeSettings) ingestWorkers() int {
	if s.IngestWorkers > 0 {
		return s.IngestWorkers
	}
	return 8 * max(s.Threads, runtime.GOMAXPROCS(0))
}

func (s runtimeSettings) outboundWindow() int {
	if s.OutboundWindow > 0 {
		return s.OutboundWindow
	}
	return outboundStreamWindow
}

func (s runtimeSettings) metadataOptions() metadata.Options {
	return metadata.Options{Readers: s.MetadataReaders, BatchSize: s.WriteBatch}
}

func (s runtimeSettings) queueOptions() queue.Options {
	return queue.Options{BatchSize: s.WriteBatch}
}

func (s runtimeSettings) maxSessions() int {
	if s.MaxSessions <= 0 {
		return maxNNTPSessions
	}
	return s.MaxSessions
}
