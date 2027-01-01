package control

import (
	"fmt"
	"net"
	"unsafe"

	"golang.org/x/sys/unix"
)

// From NetBSD's sys/un.h. golang.org/x/sys has neither these nor getpeereid.
const (
	solLocal    = 0
	localPeerID = 3 // LOCAL_PEEREID
)

// unpcbid is the answer to LOCAL_PEEREID.
type unpcbid struct {
	pid  int32
	euid uint32
	egid uint32
}

// socketPeerUser returns the effective user of the process that listens at the
// other end of conn, as it was when it began to listen.
func socketPeerUser(conn *net.UnixConn) (int, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0, err
	}
	var peer unpcbid
	size := uint32(unsafe.Sizeof(peer))
	var errno unix.Errno
	if err := raw.Control(func(fd uintptr) {
		_, _, errno = unix.Syscall6(unix.SYS_GETSOCKOPT, fd, solLocal, localPeerID,
			uintptr(unsafe.Pointer(&peer)), uintptr(unsafe.Pointer(&size)), 0)
	}); err != nil {
		return 0, err
	}
	if errno != 0 {
		return 0, errno
	}
	// A short answer would leave euid at 0, which is root and trusted.
	if size != uint32(unsafe.Sizeof(peer)) {
		return 0, fmt.Errorf("LOCAL_PEEREID answered %d bytes", size)
	}
	return int(peer.euid), nil
}
