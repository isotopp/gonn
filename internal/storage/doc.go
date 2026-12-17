// Package storage holds article storage: the cycbuffs, the metabufs that
// group them, the storage rules that pick a metabuf for each article, and
// the storage.yaml file with its staged proposal. It writes each metabuf
// sequentially (the metabuf rotation), keeps the ring horizon of each
// metabuf, and sweeps references to overwritten articles.
//
// # Locks
//
// The Manager's lock is held while storage changes (sync, reload, and the
// buffer lifecycle commands), and guards the sync in progress. The active
// Snapshot is read without a lock, so no reader or filing waits for a change.
//
// Each buffer has a gate (package gate). A filing is inside from its spool
// append until its metadata is filed, which on a full disk can take until there
// is space. Drain and retire shut the gate, so nobody new gets in, and wait for
// those inside. They give up with the article store's error once it takes no
// articles. They do so before they take the Manager's lock, and a drain works
// without it. Removals, which hold it, only try the gate.
//
// Lock order: the daemon's mutex (when a caller holds it), a shut gate, the
// Manager's lock, a metabuf's turn lock, the spool writer. Filings start at the
// turn lock and never take the Manager's lock. A filing that finds the gate shut
// waits without its turn lock, since whoever has shut it may need that lock.
// Storage changes take turn locks under the Manager's lock: placing added
// members and forgetting removed metabufs during a sync, and leaving the
// rotation when a member is retired. The rotation's own mutex only guards its
// map of turns and is never held while taking another lock. Nothing in this
// package takes the daemon's mutex.
//
// The expiry exclusion (BeginExpiry) comes before all of these, the
// daemon's mutex included: daily expiry holds it for its whole run, and a
// wrap sweep pass holds it while it runs, skipping its turn if expiry has
// it. Neither holds the Manager's lock while it clears references; both
// take it afterwards to remove the cycbuffs marked for automatic removal.
package storage
