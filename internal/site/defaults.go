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
	// JunkBufferBytes is the size of the buffer for the group junk, unless the
	// operator gives another.
	JunkBufferBytes = 256 << 20
	// SpamBufferBytes is the size of the buffer for the group spam.
	SpamBufferBytes = 64 << 20
	// ExpiryBatch is how many cycbuff references expiry and drain change per
	// commit. Small batches keep the writer free for arriving articles.
	ExpiryBatch = 128
	// DefaultMaxSessions is the default GONN_MAX_SESSIONS: NNTP sessions
	// served at once, of peers and readers together.
	DefaultMaxSessions = 256
	// DefaultMaxLoginSessionsPerAddress is the default
	// GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS: NNTP sessions that have not
	// logged in from one address (IPv6 by /64).
	DefaultMaxLoginSessionsPerAddress = 8
	// DefaultOutboundWindow is the default GONN_OUTBOUND_WINDOW: at most
	// this many articles per round trip on each connection to a downstream.
	DefaultOutboundWindow = 256
	// DefaultMinFree is the default GONN_MIN_FREE: admission pauses while a
	// filesystem holding the article store, metadata.sqlite or a peer queue
	// has less free.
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
	// DefaultLoginWait is the default web.login-wait: how long a
	// web login waits for a hashing slot. It matches the NNTP login
	// deadline.
	DefaultLoginWait = 20 * time.Second
	// DefaultWebConnectionsPerAddress is the default
	// web.max-connections-per-address: web connections from one address,
	// IPv6 by /64, at once.
	DefaultWebConnectionsPerAddress = 100
	// DefaultSessionsPerReader is the default
	// reader.max-sessions-per-account: NNTP sessions of one reader account.
	// Some newsreaders open more than eight.
	DefaultSessionsPerReader = 16
	// DefaultPostsPerHour and DefaultModeratedPostsPerHour are the defaults
	// of reader.posts-per-hour and reader.moderated-posts-per-hour: how many
	// posts one reader account may make in an hour, and how many of them to
	// moderated groups.
	DefaultPostsPerHour          = 60
	DefaultModeratedPostsPerHour = 10
)
