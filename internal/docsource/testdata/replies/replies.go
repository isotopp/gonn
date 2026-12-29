// Package replies keeps the rule for replies.
package replies

import (
	"fmt"
	"io"
	"net"
	"time"
)

type session struct{ conn net.Conn }

type line struct {
	code int
	text string
}

var full = newLine(400, "Too many")

func newLine(code int, text string) line { return line{code, text} }

func (l line) write(to io.Writer) { fmt.Fprintf(to, "%03d %s\r\n", l.code, l.text) }

func (s session) reply(code int, text string) { newLine(code, text).write(s.conn) }

func (s session) Answer(id string, n int) {
	_ = s.conn.SetDeadline(time.Now())
	s.reply(200, "Ready")
	s.reply(223, fmt.Sprintf("%d %s", n, id)+" found")
	s.reply(500, id)
}
