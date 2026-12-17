// Package management serves the web apps (the built assets of gonn/web),
// each version under its own prefix while its app is switched on; the peers'
// API below /peers/, where a peer's dedicated login reads and changes the peer's
// requested subscription; the newsreader's API (internal/readerapi) below
// /readers/; and the metrics: over HTTPS with a bearer token,
// and over plain HTTP on a listener of its own.
// It renders the counters as the stats text and in the Prometheus format.
// It also owns the peer directories: it reads the peer registry from the
// identity and subscription files (LoadPeerRegistry), builds the peer
// changes the daemon's peer and peer user commands ask for and saves them
// (SavePeer), and reads and writes the subscription files, for the HTTPS
// API and for the daemon's subscription commands. These functions take
// the registry as a value and return the next one; the daemon calls them
// under its mutex and publishes the result.
//
// Each Service owns its two listeners, which a reload changes in two steps:
// PrepareHTTPS and PrepareMetrics bind the new endpoints, and the Change is
// then committed or discarded. Committing also replaces the routes of the
// HTTPS listener, so a switched web app does not need a new listener.
//
// # Daemon state
//
// The handlers read the peer registry, the web settings, the metrics token
// file and the peer directory, and a subscription update publishes a new
// registry. The daemon owns them. The handlers reach them
// only through Options.Locked, which the daemon implements by taking its
// mutex and calling back with a Daemon value. Each callback is one section
// under the daemon's mutex, the same sections the handlers held before the
// package split, so a subscription update still checks the credential and
// the subscription and publishes the registry in one step.
//
// # Locks
//
// Lock order: the daemon's mutex (held around the Locked callbacks, and by
// the callers of PrepareHTTPS, PrepareMetrics, Commit, Discard, Address and
// MetricsAddress, which must not run concurrently and which the daemon
// serializes with it), then admission's groups lock (Groups, called inside
// a callback). The lock of the request tracker is a leaf. Nothing in this
// package takes the daemon's mutex itself, and no lock of this package is
// held while a callback runs. Counting reads admission, storage, the metadata
// store and outbound outside the daemon's mutex, as before.
package management
