// Package storage holds article storage: the cycbuffs, the metabufs that
// group them, the storage rules that pick a metabuf for each article, and
// the storage.yaml file with its staged proposal. It writes each metabuf
// sequentially (the metabuf rotation), keeps the ring horizon of each
// metabuf, and sweeps references to overwritten articles.
//
// # Locks
//
// The Manager's lock guards the active Snapshot and the sync in progress.
// Filings read the snapshot under it and release it before they file;
// storage changes (sync, reload, and the buffer lifecycle commands) hold
// it while they change storage. It replaces the daemon's mutex, which
// guarded storage before the package split.
//
// Lock order: the daemon's mutex (when a caller holds it), the Manager's
// lock, a metabuf's turn lock, a buffer's gate, the spool writer. Filings
// start at the turn lock and never take the Manager's lock while they hold
// a turn lock or a gate. Storage changes take turn locks under the
// Manager's lock: placing added members and forgetting removed metabufs
// during a sync, and leaving the rotation when a member is retired.
// Retiring releases the buffer's gate before it leaves the rotation, since
// the gate comes after the turn lock. The rotation's own mutex only guards
// its map of turns and is never held while taking another lock. Nothing in
// this package takes the daemon's mutex.
//
// The expiry exclusion (BeginExpiry) comes before all of these, the
// daemon's mutex included: daily expiry holds it for its whole run, and a
// wrap sweep pass holds it while it runs, skipping its turn if expiry has
// it. Neither holds the Manager's lock while it clears references; both
// take it afterwards to remove the cycbuffs marked for automatic removal.
package storage
