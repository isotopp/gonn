package site

import "time"

// The built-in defaults of configuration that packages above site use. They
// live here, below those packages, so the configuration can name them; the
// packages receive the effective values.
const (
	// DefaultControlPath is the control socket of a new site.
	DefaultControlPath = "run/control.sock"
	// DefaultExpiryTime is the local time of the daily article expiry.
	DefaultExpiryTime = "03:14"
	// ExpiryBatch is how many records expiry and drain change per
	// transaction: history entries and ownership records, cycbuff
	// references, and queued deliveries alike. Small batches keep the
	// writer free for arriving articles.
	ExpiryBatch = 128
	// DefaultMaxSessions is the default GONN_MAX_SESSIONS: NNTP sessions
	// served at once by each service.
	DefaultMaxSessions = 128
	// DefaultMaxLoginSessionsPerAddress is the default
	// GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS: sessions that have not logged in
	// from one address (IPv6 by /64) on each service.
	DefaultMaxLoginSessionsPerAddress = 8
	// DefaultOutboundWindow is the default GONN_OUTBOUND_WINDOW: at most
	// this many articles per round trip on each connection to a downstream.
	DefaultOutboundWindow = 256
	// DefaultMinFree is the default GONN_MIN_FREE: admission pauses while a
	// filesystem holding metadata.sqlite or a peer queue has less free.
	DefaultMinFree = 1 << 30
	// DefaultStorageMetricsInterval is how often the background refresher
	// recounts the references to each cycbuff for gonn stats.
	DefaultStorageMetricsInterval = time.Minute
	// DefaultMaxPendingControls is the default GONN_MAX_PENDING_CONTROLS:
	// control messages pending review beyond which new ones are not
	// listed.
	DefaultMaxPendingControls = 10000
	// DefaultLoginDeadline is the default login.deadline: how long an NNTP
	// session may take from its accept to a successful login.
	DefaultLoginDeadline = 20 * time.Second
	// DefaultLoginWait is the default management.login-wait: how long a
	// management login waits for a hashing slot. It matches the NNTP login
	// deadline.
	DefaultLoginWait = 20 * time.Second
	// DefaultPostsPerHour and DefaultModeratedPostsPerHour are the defaults
	// of reader.posts-per-hour and reader.moderated-posts-per-hour: how many
	// posts one reader account may make in an hour, and how many of them to
	// moderated groups.
	DefaultPostsPerHour          = 60
	DefaultModeratedPostsPerHour = 10
)
