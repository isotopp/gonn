// Package nntp serves NNTP. A Service is either the transit service, where
// peers log in and offer articles with IHAVE or streaming (CHECK and
// TAKETHIS), or the reader service, where local readers log in, browse and
// read the carried groups, and post. Each Service owns its listeners, which
// a reload changes in two steps: Prepare binds the new endpoints, and the
// Change is then committed or discarded.
//
// What a reader may see and do is decided by the reader core
// (internal/reader), which has the accounts, finds the articles and posts.
// This package turns commands into calls to it, and its answers and errors
// into replies. Transit reads articles for HEAD and STAT through it too.
//
// # Settings
//
// Sessions work from the peer registry, the path identity, whether the
// reader service is enabled, and the login deadline. The daemon owns them
// and hands them over with Access.Publish after every change, in one step;
// the Access, shared by both services, keeps the last copy and reads it
// under its own lock, so the sessions never take the daemon's mutex. The
// reader core gets its settings from the daemon in the same way. Articles
// are offered through admission, which keeps its own article settings and
// catalogue.
//
// # Locks
//
// The Access lock guards the published Settings, and nothing else is taken
// while it is held. The order of all locks, with the reader core's post lock,
// is in that package and in the daemon's documentation. The listener calls
// Prepare, Commit, Discard and Address must not run concurrently; the daemon
// serializes them with its mutex, which nothing in this package takes. The
// reader core, the peer flow, admission and storage are called with no lock
// of this package held.
package nntp
