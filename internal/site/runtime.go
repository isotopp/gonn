package site

import (
	"fmt"
	"math"
	"runtime"
	"strconv"
	"strings"
	"time"

	"gonn/internal/checkgroups"
	"gonn/internal/loginguard"
	"gonn/internal/metadata"
	"gonn/internal/queue"
	"gonn/internal/sitefile"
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
	minFreeEnv         = "GONN_MIN_FREE"
	// maxPendingControlsEnv limits the control messages pending review.
	maxPendingControlsEnv = "GONN_MAX_PENDING_CONTROLS"
	// checkgroupsMaxBytesEnv and checkgroupsMaxLinesEnv bound the body of
	// a checkgroups that is listed, and maxPendingCheckgroupsBytesEnv the
	// group lists of all pending checkgroups.
	checkgroupsMaxBytesEnv        = "GONN_CHECKGROUPS_MAX_BYTES"
	checkgroupsMaxLinesEnv        = "GONN_CHECKGROUPS_MAX_LINES"
	maxPendingCheckgroupsBytesEnv = "GONN_MAX_PENDING_CHECKGROUPS_BYTES"
	// StorageMetricsIntervalEnv sets how often the storage section of
	// gonn stats recounts each cycbuff's references.
	StorageMetricsIntervalEnv = "GONN_STORAGE_METRICS_INTERVAL"

	// maxLoginSessionsPerAddressEnv bounds the sessions from one address
	// that have not logged in, on each NNTP service.
	maxLoginSessionsPerAddressEnv = "GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS"
)

// Environment variables that set the login failure counter.
const (
	loginWindowEnv       = "GONN_LOGIN_WINDOW"
	loginDelayAfterEnv   = "GONN_LOGIN_DELAY_AFTER"
	loginMaxDelayEnv     = "GONN_LOGIN_MAX_DELAY"
	loginLockoutAfterEnv = "GONN_LOGIN_LOCKOUT_AFTER"
	loginLockoutEnv      = "GONN_LOGIN_LOCKOUT"
)

// Runtime holds the effective runtime settings, from the environment. A
// zero field selects the built-in default, so tests can construct a server
// without them.
type Runtime struct {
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
	// StorageMetricsInterval is how often each cycbuff's references are
	// recounted for gonn stats. Zero selects DefaultStorageMetricsInterval.
	StorageMetricsInterval time.Duration
	// MinFree is the free space, in bytes, below which a filesystem holding
	// metadata.sqlite or a peer queue pauses admission. Zero turns the
	// check off; RuntimeFromEnv sets DefaultMinFree unless GONN_MIN_FREE
	// says otherwise.
	MinFree int64
	// Login sets the login failure counter. RuntimeFromEnv starts from
	// loginguard.DefaultOptions; a zero LockoutAfter turns the address
	// lockout off.
	Login loginguard.Options
	// MaxPendingControls is the number of control messages pending review
	// beyond which new ones are not listed. Zero selects
	// DefaultMaxPendingControls.
	MaxPendingControls int
	// CheckgroupsMaxBytes and CheckgroupsMaxLines bound the body of a
	// checkgroups that is listed, and MaxPendingCheckgroupsBytes the
	// stored group lists of all pending checkgroups. Zero selects the
	// default.
	CheckgroupsMaxBytes        int64
	CheckgroupsMaxLines        int
	MaxPendingCheckgroupsBytes int64

	// MaxLoginSessionsPerAddress bounds the sessions of each NNTP service
	// from one address, IPv6 by /64, that have not logged in. Zero selects
	// DefaultMaxLoginSessionsPerAddress.
	MaxLoginSessionsPerAddress int
}

// RuntimeFromEnv returns the effective settings, with defaults for
// unset variables. Counts must be positive integers, an interval is a Go
// duration such as 500ms, and a size uses KiB, MiB, or GiB. GONN_MIN_FREE
// is a size, or 0, and GONN_LOGIN_LOCKOUT_AFTER a count, or 0.
func RuntimeFromEnv(lookup func(string) (string, bool)) (Runtime, error) {
	settings := Runtime{
		MaxSessions:    DefaultMaxSessions,
		WriteBatch:     sqlbatch.DefaultSize,
		OutboundWindow: DefaultOutboundWindow,
		MinFree:        DefaultMinFree,
		Login:          loginguard.DefaultOptions(),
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
		{maxLoginSessionsPerAddressEnv, &settings.MaxLoginSessionsPerAddress},
		{metadataReadersEnv, &settings.MetadataReaders},
		{writeBatchEnv, &settings.WriteBatch},
		{outboundWindowEnv, &settings.OutboundWindow},
		{loginDelayAfterEnv, &settings.Login.DelayAfter},
		{maxPendingControlsEnv, &settings.MaxPendingControls},
		{checkgroupsMaxLinesEnv, &settings.CheckgroupsMaxLines},
	} {
		value, set := lookup(count.name)
		if !set {
			continue
		}
		n, err := strconv.Atoi(value)
		if err != nil || n <= 0 {
			return Runtime{}, fmt.Errorf("%s must be a positive integer, not %q", count.name, value)
		}
		*count.target = n
	}
	if value, set := lookup(syncIntervalEnv); set {
		interval, err := time.ParseDuration(value)
		if err != nil || interval <= 0 {
			return Runtime{}, fmt.Errorf("%s must be a positive duration such as 1s, not %q", syncIntervalEnv, value)
		}
		settings.Spool.SyncInterval = interval
	}
	if value, set := lookup(StorageMetricsIntervalEnv); set {
		interval, err := time.ParseDuration(value)
		if err != nil || interval <= 0 {
			return Runtime{}, fmt.Errorf("%s must be a positive duration such as 1m, not %q", StorageMetricsIntervalEnv, value)
		}
		settings.StorageMetricsInterval = interval
	}
	for _, interval := range []struct {
		name   string
		target *time.Duration
	}{
		{loginWindowEnv, &settings.Login.Window},
		{loginMaxDelayEnv, &settings.Login.MaxDelay},
		{loginLockoutEnv, &settings.Login.Lockout},
	} {
		value, set := lookup(interval.name)
		if !set {
			continue
		}
		d, err := time.ParseDuration(value)
		if err != nil || d <= 0 {
			return Runtime{}, fmt.Errorf("%s must be a positive duration such as 10m, not %q", interval.name, value)
		}
		*interval.target = d
	}
	if value, set := lookup(loginLockoutAfterEnv); set {
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return Runtime{}, fmt.Errorf("%s must be a positive integer, or 0 to turn the lockout off, not %q", loginLockoutAfterEnv, value)
		}
		settings.Login.LockoutAfter = n
	}
	for _, size := range []struct {
		name   string
		target *int64
	}{
		{syncBytesEnv, &settings.Spool.SyncBytes}, {spoolReserveEnv, &settings.Spool.Reserve},
		{checkgroupsMaxBytesEnv, &settings.CheckgroupsMaxBytes},
		{maxPendingCheckgroupsBytesEnv, &settings.MaxPendingCheckgroupsBytes},
	} {
		value, set := lookup(size.name)
		if !set {
			continue
		}
		bytes, err := sitefile.ParseCapacity(value)
		if err != nil {
			return Runtime{}, fmt.Errorf("%s: %w", size.name, err)
		}
		*size.target = bytes
	}
	if value, set := lookup(minFreeEnv); set {
		if strings.TrimSpace(value) == "0" {
			settings.MinFree = 0
		} else {
			bytes, err := sitefile.ParseCapacity(value)
			if err != nil {
				return Runtime{}, fmt.Errorf("%s: %w, or 0 to turn the free-space check off", minFreeEnv, err)
			}
			settings.MinFree = bytes
		}
	}
	return settings, nil
}

// Apply sets GOMAXPROCS when configured, and fills in the defaults that
// depend on it. It returns the settings to use. It changes the whole
// process, so the daemon calls it once, at start.
func (s Runtime) Apply() Runtime {
	if s.Threads > 0 {
		runtime.GOMAXPROCS(s.Threads)
	}
	s.Threads = runtime.GOMAXPROCS(0)
	if s.MetadataReaders == 0 {
		s.MetadataReaders = s.Threads
	}
	s.IngestWorkers = s.IngestLimit()
	return s
}

// IngestLimit is the number of articles filed at once across all transit
// sessions.
func (s Runtime) IngestLimit() int {
	if s.IngestWorkers > 0 {
		return s.IngestWorkers
	}
	return 8 * max(s.Threads, runtime.GOMAXPROCS(0))
}

// StreamWindow is the number of CHECKs outstanding on each streaming
// downstream connection.
func (s Runtime) StreamWindow() int {
	if s.OutboundWindow > 0 {
		return s.OutboundWindow
	}
	return DefaultOutboundWindow
}

// MetadataOptions are the options for opening the metadata store.
func (s Runtime) MetadataOptions() metadata.Options {
	return metadata.Options{Readers: s.MetadataReaders, BatchSize: s.WriteBatch}
}

// QueueOptions are the options for opening the peer queues.
func (s Runtime) QueueOptions() queue.Options {
	return queue.Options{BatchSize: s.WriteBatch}
}

// SessionLimit is the number of NNTP sessions each service serves at once.
func (s Runtime) SessionLimit() int {
	if s.MaxSessions <= 0 {
		return DefaultMaxSessions
	}
	return s.MaxSessions
}

// LoginSessionsPerAddress is the number of sessions from one address, IPv6
// by /64, that each NNTP service serves at once before they log in.
func (s Runtime) LoginSessionsPerAddress() int {
	if s.MaxLoginSessionsPerAddress <= 0 {
		return DefaultMaxLoginSessionsPerAddress
	}
	return s.MaxLoginSessionsPerAddress
}

// StorageMetricsPeriod is how often each cycbuff's references are recounted.
func (s Runtime) StorageMetricsPeriod() time.Duration {
	if s.StorageMetricsInterval > 0 {
		return s.StorageMetricsInterval
	}
	return DefaultStorageMetricsInterval
}

// PendingControlLimit is the number of control messages pending review
// beyond which new ones are not listed.
func (s Runtime) PendingControlLimit() int {
	if s.MaxPendingControls > 0 {
		return s.MaxPendingControls
	}
	return DefaultMaxPendingControls
}

// CheckgroupsLimits bound the body of a checkgroups that is listed.
func (s Runtime) CheckgroupsLimits() checkgroups.Limits {
	limits := checkgroups.Limits{Bytes: checkgroups.DefaultMaxBodyBytes, Lines: checkgroups.DefaultMaxBodyLines}
	if s.CheckgroupsMaxBytes > 0 {
		limits.Bytes = int(min(s.CheckgroupsMaxBytes, math.MaxInt))
	}
	if s.CheckgroupsMaxLines > 0 {
		limits.Lines = s.CheckgroupsMaxLines
	}
	return limits
}

// PendingCheckgroupsLimit bounds the stored group lists of all pending
// checkgroups together, in bytes.
func (s Runtime) PendingCheckgroupsLimit() int64 {
	if s.MaxPendingCheckgroupsBytes > 0 {
		return s.MaxPendingCheckgroupsBytes
	}
	return metadata.DefaultMaxPendingCheckgroupsBytes
}
