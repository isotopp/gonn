// Package badreplies breaks the rule for replies in each line with a want.
package badreplies

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/textproto"
)

type line struct {
	code int
	text string
}

type session struct{ conn net.Conn }

func (s session) reply(code int, text string) {}

func (s session) block() *bufio.Writer { return bufio.NewWriter(s.conn) }

func (s session) Answer(format string, n int) {
	io.WriteString(s.conn, "499 a")                             // want a connection
	fmt.Fprint(s.conn, "499 b")                                 // want a connection
	fmt.Fprintf(s.conn, "%d %s\r\n", n, "c")                    // want a connection
	fmt.Fprintf(s.conn, "%s\r\n", "499 d")                      // want a connection
	fmt.Fprintf(s.conn, format, n)                              // want a connection
	s.conn.Write([]byte("e"))                                   // want a connection
	_ = s.conn.Write                                            // want a connection
	var to io.Writer = s.conn                                   // want a connection
	io.WriteString(to, "499 f")                                 // want begins as a reply
	to.Write([]byte("499 g"))                                   // want begins as a reply
	fmt.Fprintf(s.block(), "%d %s\r\n", n, "h")                 // want begins as a reply
	textproto.NewWriter(s.block()).PrintfLine("499 m")          // want begins as a reply
	s.reply(n, "i")                                             // want no constant
	reply := s.reply                                            // want as a value
	func(code int, text string) { s.reply(code, text) }(1, "j") // want no constant
	l := line{499, "k"}                                         // want written out
	l = line{text: "l"}                                         // want the text
	l.code = 499                                                // want the code
	_, _ = reply, l
}
