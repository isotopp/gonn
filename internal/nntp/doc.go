// Package nntp serves NNTP. A Service is either the transit service, where
// peers log in and offer articles with IHAVE or streaming (CHECK and
// TAKETHIS), or the reader service, where local readers log in, browse and
// read the carried groups, and post. Each Service owns its listeners, which
// a reload changes in two steps: Prepare binds the new endpoints, and the
// Change is then committed or discarded. The package also reads and changes
// the reader accounts file.
//
// # Settings
//
// Sessions work from the peer registry, the reader accounts, whether the
// reader service is enabled, the carried catalogue, the path identity, the
// complaints address, the login deadline, the post limits, the message of
// the day, the moderators list and the mail settings. The daemon owns them
// and hands them over with Access.Publish after every change, in one step;
// the Access, shared by both services, keeps the last copy and reads it
// under its own lock, so the sessions never take the daemon's mutex. Articles are offered and filed through admission,
// which keeps its own article settings and catalogue.
//
// # Locks
//
// The post lock of the Access is a gate (package gate). Reader posts are inside
// while they are checked and filed, and HoldPosts shuts it, which the daemon
// calls before a change to what a post is authorized under. HoldPosts gives up
// if a post cannot be filed because the disk is full. So a post sees the
// reader's policy, the catalogue and the settings of one moment, as it did
// under the daemon's mutex before the package split. The Access lock guards
// the published Settings, and nothing else is taken while it is held. The
// counter of the post limits (postlimit.Counter) has a lock of its own, held
// only within a call, so a slot can be given back without the post lock.
//
// A post for a moderator is mailed without any lock. While the post lock is
// held, the post is checked, and the address, the mail settings and the
// slots of the post limits are taken (moderatorMail); then the lock is
// released and the mail is sent. A mail server that hangs so holds up only
// the poster's session, not reload or another post.
//
// Lock order: the post lock, the daemon's mutex (when a caller holds it:
// Publish, and the listener calls Prepare, Commit, Discard and Address,
// which must not run concurrently and which the daemon serializes with it),
// admission's and storage's locks, then the Access lock. A reader post
// holds the post lock while it reads the Access and calls admission and
// storage, but holds the Access lock only to copy the Settings. Nothing in
// this package takes the daemon's mutex, and the peer flow, admission and
// storage are called with no lock of this package held other than the post
// lock.
package nntp
