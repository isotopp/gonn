package control

import (
	"context"
	"net"
	"os"
	"os/user"
	"strconv"
	"strings"
	"unicode/utf8"
)

// maxUser is the size in bytes to which the name of a user is cut.
const maxUser = 64

// sudoUser is who used sudo to run this command, or empty.
func sudoUser() string { return plainUser(os.Getenv("SUDO_USER")) }

// UserOf says who runs the command at the other end of conn: as the command said, else the
// user of its process if that is not the one of gonn. It is empty if neither says more than
// that somebody could reach the socket. Whoever reaches it can say any name.
func UserOf(conn *net.UnixConn, said string) string {
	if said = plainUser(said); said != "" {
		return said
	}
	id, err := peerUser(conn)
	if err != nil || id == caller() {
		return ""
	}
	if found, err := user.LookupId(strconv.Itoa(id)); err == nil {
		return plainUser(found.Username)
	}
	return strconv.Itoa(id)
}

// plainUser drops what does not print from a name, and cuts it.
func plainUser(name string) string {
	return cut(strings.Map(func(r rune) rune {
		if r == utf8.RuneError || !strconv.IsPrint(r) {
			return -1
		}
		return r
	}, name), maxUser)
}

type userKey struct{}

// WithUser returns a context for an action that the command of this user asked for.
func WithUser(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, userKey{}, name)
}

// User returns who ran the command that asked for the action of ctx, or empty if that is
// not known or no command did.
func User(ctx context.Context) string {
	name, _ := ctx.Value(userKey{}).(string)
	return name
}
