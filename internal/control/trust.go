package control

import (
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"syscall"

	"github.com/isotopp/gonn/internal/sitefile"
)

// The caller of a command, and the user of the process that listens at the
// other end of a socket. Tests replace them, as they have only one user.
var (
	caller   = os.Geteuid
	peerUser = socketPeerUser
)

// readAddress returns the path of the control socket from the address file of
// the site directory. It refuses a file of a user that is not trusted.
func readAddress(site string) (string, error) {
	path := sitefile.Path(site, AddressFile)
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	if owner := ownerOf(info); !trusted(site, owner) {
		return "", untrusted(path+" belongs to", owner)
	}
	address, err := io.ReadAll(file)
	return strings.TrimSuffix(string(address), "\n"), err
}

// checkPeer refuses a connection to the socket at address if the process that
// listens there runs as a user that is not trusted. The owner of the socket's
// file would say less: the file can be replaced between the check and the
// connection.
func checkPeer(site, address string, conn *net.UnixConn) error {
	user, err := peerUser(conn)
	if err != nil {
		return fmt.Errorf("%s: who listens there: %w", address, err)
	}
	if !trusted(site, user) {
		return untrusted("whoever listens at "+address+" is", user)
	}
	return nil
}

// trusted reports whether a request may go to a daemon of user. For root, that is
// also the owner of site.yaml, as gonn has a user of its own. For anybody else it
// is not: they cannot reach the socket of another user's gonn, and in a
// directory that somebody prepared, site.yaml is theirs too.
func trusted(site string, user int) bool {
	me := caller()
	if user == me || user == 0 {
		return true
	}
	if me != 0 {
		return false
	}
	info, err := os.Stat(sitefile.Path(site, "site.yaml"))
	return err == nil && user == ownerOf(info)
}

func untrusted(what string, user int) error {
	others := "you nor root"
	if caller() == 0 {
		others = "root nor the owner of site.yaml"
	}
	return fmt.Errorf("%s user %d, which is neither %s, so nothing was sent; check the site directory, name it with --site or GONN_SITE, and run the command as the user of gonn", what, user, others)
}

func ownerOf(info os.FileInfo) int {
	return int(info.Sys().(*syscall.Stat_t).Uid)
}
