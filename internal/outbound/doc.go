// Package outbound delivers accepted articles to downstream peers. It keeps
// one queue (package peerqueue) per peer, queues each accepted article for the peers
// whose subscription matches it, and runs one delivery worker per peer that
// offers the queued articles over IHAVE or streaming (CHECK and TAKETHIS), on
// as many connections as the backlog needs and the agreement allows.
// It also counts each downstream's replies, purges and counts waiting
// deliveries, and expires the queues.
//
// # Settings
//
// Delivery reads the peer registry and whether transit is enabled. The
// daemon owns them and hands them over with Publish whenever they change;
// the Service keeps the last copy and reads it under its own lock, so it
// never takes the daemon's mutex.
//
// # Locks
//
// The Service's lock guards the published Settings. Attaching a delivery
// worker checks that transit is enabled and attaches the worker to the peer
// flow under it, as one step, so a worker cannot attach after Publish
// disabled transit. It replaces the daemon's mutex, which guarded the
// delivery settings before the package split.
//
// Lock order: the daemon's mutex (when a caller holds it: Publish), the
// Service's lock, the peer flow's lock. The queue locks (the map of open
// queues, then one queue's slot) are never held together with the
// Service's lock. Nothing in this package takes the daemon's mutex.
package outbound
