package nntp_test

import (
	"testing"

	"gonn/internal/nntp"
	"gonn/internal/reader"
)

// LIST MOTD of RFC 6048 §2.5: 215 with the message dot-stuffed in CRLF
// lines, an empty block for an empty message, 503 without one, 501 with
// an argument. Like the other reader commands it needs a login.
func TestReaderLISTMOTD(t *testing.T) {
	s := newTestSite(t, nntp.ReaderRole, siteOptions{})
	before := s.dial(true)
	before.do("LIST MOTD", 480)

	c := s.reader()
	c.exchange("LIST MOTD", "503 No message of the day")
	c.exchange("list motd", "503 No message of the day")
	c.exchange("LIST MOTD now", "501 LIST MOTD takes no argument")

	publish := func(text string) {
		t.Helper()
		motd, err := reader.ParseMotd([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		settings := s.settings
		settings.Motd = motd
		s.access.Publish(settings)
	}
	publish("Welcome to gonn.\n.\n.hidden\n\n\tindented\n")
	c.write("LIST MOTD\r\n")
	c.expectLine("215 Message of the day follows")
	for _, want := range []string{"Welcome to gonn.", "..", "..hidden", "", "\tindented", "."} {
		c.expectLine(want)
	}
	c.exchange("LIST MOTD x", "501 LIST MOTD takes no argument")

	publish("")
	expectLines(t, c.doBlock("LIST MOTD", "215 Message of the day follows"))
}
