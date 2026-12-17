package site

import (
	"math"
	"runtime"
	"time"

	"gonn/internal/articles"
	"gonn/internal/checkgroups"
	"gonn/internal/loginguard"
	"gonn/internal/metadata"
	"gonn/internal/queue"
	"gonn/internal/spool"
	"gonn/internal/sqlbatch"
)

// Runtime holds the effective runtime settings (RuntimeFrom). A
// zero field selects the built-in default, so tests can construct a server
// without them.
type Runtime struct {
	// Threads is the GOMAXPROCS value. Zero keeps Go's default, which
	// follows the CPU count and any container CPU limit.
	Threads int
	// IngestWorkers limits articles being filed at once across all transit
	// sessions. Filings mostly wait for the commit they share, so
	// the default is several per thread.
	IngestWorkers   int
	MaxSessions     int
	MetadataReaders int
	WriteBatch      int
	// OutboundWindow limits CHECKs outstanding on each streaming connection
	// to a downstream. Its throughput is at most this many articles per
	// round trip, and each one holds its article in memory until answered.
	OutboundWindow int
	Spool          spool.Options
	// StorageMetricsInterval is how often each cycbuff's references are
	// recounted for gonn stats. Zero selects DefaultStorageMetricsInterval.
	StorageMetricsInterval time.Duration
	// MinFree is the free space, in bytes, below which a filesystem holding
	// the article store, metadata.sqlite or a peer queue pauses admission.
	// Zero turns the check off; RuntimeFrom sets DefaultMinFree unless
	// disk.min-free says otherwise.
	MinFree int64
	// Login sets the login failure counter. RuntimeFrom starts from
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

	// CheckMetadataAtStart checks the metadata database
	// (metadata.Store.QuickCheck) and the article store (articles.Verify)
	// before the daemon starts its services.
	CheckMetadataAtStart bool
}

// defaultRuntime returns the settings when no source sets any.
func defaultRuntime() Runtime {
	return Runtime{
		MaxSessions:          DefaultMaxSessions,
		WriteBatch:           sqlbatch.DefaultSize,
		OutboundWindow:       DefaultOutboundWindow,
		MinFree:              DefaultMinFree,
		CheckMetadataAtStart: true,
		Login:                loginguard.DefaultOptions(),
		Spool: spool.Options{
			SyncInterval: spool.DefaultSyncInterval,
			SyncBytes:    spool.DefaultSyncBytes,
			Reserve:      spool.DefaultReserve,
		},
	}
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

// ArticleOptions are the options for opening the article store.
func (s Runtime) ArticleOptions() articles.Options {
	return articles.Options{BatchSize: s.WriteBatch}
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
