// Package disksync flushes files to disk. Every sync gonn makes goes
// through it, apart from those that the databases make: SQLite follows
// Synchronous, and package pebblefs makes or leaves out those of Pebble by
// the rules of this package.
//
// A binary or test built with the tag gonnnosync skips the flushes: Enabled
// is false, File and Data flush nothing, and the databases sync nothing. Nearly
// every test creates a site or a database, and running side by side they
// queue for the disk, so most of a test run is waiting for flushes. No test
// cuts the power, and a killed process keeps what it wrote without them.
// The tag is for tests only: an OS crash or a power loss can leave the
// stores of such a build corrupt.
package disksync

// Tag is the build tag that turns the syncs off.
const Tag = "gonnnosync"
