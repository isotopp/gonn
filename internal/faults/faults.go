// Package faults holds the fault hooks of the daemon tests, and the free
// space check that the hooks can fake.
//
// The hooks exist only in a binary built with the tag gonnfaults. In every
// other build the hook methods return nil, so the stores keep their own
// syncs and connections, and FreeSpace asks the filesystem.
//
// A gonnfaults build reads the file FileName in the site directory. It
// checks the file's identity, size and modification time on every hooked
// sync and write, and rereads it when they change, so a test can set and
// lift faults while the daemon runs. Tests should replace the file by
// renaming a new one into place. A missing file sets no fault.
//
// The file holds one fault per line. Blank lines and text after "#" are
// ignored, and an invalid line is logged and ignored. A store is named as
// in the sync round: "cycbuff:<name>", "articles", "metadata" or
// "queue:<peer>".
//
//	sync <store> hold          the store's file syncs wait until the line goes
//	sync <store> fail [errno]  the store's file syncs fail, with EIO by default;
//	                           the article store waits after ENOSPC
//	write <store> <errno>      commits to metadata, article writes to
//	                           cycbuff:<name>, or writes to the files of
//	                           queue:<peer>, fail
//	write articles <errno>     each write to a file of the article store fails;
//	                           the store repeats it as long as it is ENOSPC,
//	                           and has failed after any other
//	space <store> <bytes>      FreeSpace for the store reports bytes; below
//	                           10 MB the article store refuses new articles
//	hash hold                  password hashes wait until the line goes
//	hash slow <duration>       each password hash first sleeps for duration
//	samples <n>                the history of metrics takes a sample whenever n
//	                           changes, and none by the clock
//	keys <address> <file>      the published keys are fetched from address/isc
//	                           and address/dana, whose certificate is in file
//
// Every password hash, faulted or not, is counted and logged as "password
// hash started count=<n>" (see Set.PasswordHash).
//
// The errno is one of ENOSPC, EDQUOT, EIO and EROFS.
package faults

import "golang.org/x/sys/unix"

// FileName is the fault file in the site directory.
const FileName = "gonnfaults"

// available returns the bytes an unprivileged user may still write on the
// filesystem holding path.
func available(path string) (uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}
