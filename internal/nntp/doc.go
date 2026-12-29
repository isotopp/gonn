// Package nntp serves NNTP to peers and readers on one pair of listeners.
// Every session starts in transit mode, where peers log in, or are known by
// their address (see below), and offer articles with IHAVE or streaming (CHECK
// and TAKETHIS). MODE READER
// switches it to reader mode, where local readers log in, browse and read
// the carried groups, and post. The Service owns its listeners, which a
// reload changes in two steps: Prepare binds the new endpoints, and the
// Change is then committed or discarded.
//
// What a reader may see and do is decided by the reader core
// (internal/reader), which has the accounts, finds the articles and posts.
// This package turns commands into calls to it, and its answers and errors
// into replies. Transit reads articles for HEAD and STAT through it too.
//
// # Legacy peers
//
// A connection to a STARTTLS listener from the address of a legacy peer may
// feed without TLS and login (legacy.go). The address is asked about once, when
// the connection comes, and never on an implicit TLS listener. STARTTLS and
// MODE READER end it. Nothing else goes by an address: readers and peers with a
// login never do.
//
// # Settings
//
// Sessions work from the peer registry, the path identity and the login
// deadline. The daemon owns them and hands them over with Access.Publish
// after every change, in one step; the Access keeps the last copy and reads
// it under its own lock, so the sessions never take the daemon's mutex.
// Whether MODE READER switches is the service's own, set by SetReaderMode. The
// reader core gets its settings from the daemon in the same way. Articles
// are offered through admission, which keeps its own article settings and
// catalogue.
//
// # Locks
//
// The Access lock guards the published Settings, and nothing else is taken
// while it is held. The same holds for the service's reader mode lock,
// which guards reader mode and the context that ends the reader-mode
// sessions. The order of all locks, with the reader core's post lock,
// is in that package and in the daemon's documentation. The listener calls
// Prepare, Commit, Discard and Address must not run concurrently; the daemon
// serializes them with its mutex, which nothing in this package takes. The
// reader core, the peer flow, admission and storage are called with no lock
// of this package held.
package nntp
