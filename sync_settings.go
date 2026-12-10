package main

import (
	"fmt"
	"time"

	"gonn/internal/spool"
)

// Environment variables that tune how often cycbuffs reach stable storage.
// They apply at daemon start, to every buffer.
const (
	syncIntervalEnv = "GONN_SYNC_INTERVAL"
	syncBytesEnv    = "GONN_SYNC_BYTES"
	spoolReserveEnv = "GONN_SPOOL_RESERVE"
)

// spoolOptionsFromEnv returns the effective settings, with defaults for
// unset variables. Each value must be positive: an interval is a Go duration
// such as 500ms, and a size uses KiB, MiB, or GiB.
func spoolOptionsFromEnv(lookup func(string) (string, bool)) (spool.Options, error) {
	options := spool.Options{
		SyncInterval: spool.DefaultSyncInterval,
		SyncBytes:    spool.DefaultSyncBytes,
		Reserve:      spool.DefaultReserve,
	}
	if value, set := lookup(syncIntervalEnv); set {
		interval, err := time.ParseDuration(value)
		if err != nil || interval <= 0 {
			return spool.Options{}, fmt.Errorf("%s must be a positive duration such as 1s, not %q", syncIntervalEnv, value)
		}
		options.SyncInterval = interval
	}
	for _, size := range []struct {
		name   string
		target *int64
	}{{syncBytesEnv, &options.SyncBytes}, {spoolReserveEnv, &options.Reserve}} {
		value, set := lookup(size.name)
		if !set {
			continue
		}
		bytes, err := parseBufferCapacity(value)
		if err != nil {
			return spool.Options{}, fmt.Errorf("%s: %w", size.name, err)
		}
		*size.target = bytes
	}
	return options, nil
}
