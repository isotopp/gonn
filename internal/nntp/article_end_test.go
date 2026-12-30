package nntp_test

import (
	"bufio"
	"net"
	"strings"
	"testing"
	"time"
)

// unclearEnd is an article whose last line ends in a bare LF before the final dot,
// and commands behind it.
func unclearEnd(id, behind string) string {
	return strings.TrimSuffix(wire(feedArticle(id, carriedGroup, "body\r\n")), "\r\n.\r\n") + "\n.\r\n" + behind
}

// If the end of an article is not clear, gonn rejects it and ends the session, and
// nothing behind it runs. The replies before it still arrive. The article stays
// wanted, since it did not arrive whole.
func TestAnUnclearEndOfAnArticleEndsTheSession(t *testing.T) {
	const id, hidden, first = "<unclear@example.net>", "<hidden@example.net>", "<first@example.net>"
	s := newTestSite(t, siteOptions{})
	block := unclearEnd(id, "TAKETHIS "+hidden+"\r\n"+wire(feedArticle(hidden, carriedGroup, "hidden\r\n")))
	ends := func(c *client, send string, replies ...string) {
		t.Helper()
		c.writeAsync(send)
		for _, want := range replies {
			c.expectLine(want)
		}
		c.expectClosed()
	}
	t.Run("TAKETHIS", func(t *testing.T) {
		ends(s.feed(), "TAKETHIS "+first+"\r\n"+wire(feedArticle(first, carriedGroup, "body\r\n"))+"TAKETHIS "+id+"\r\n"+block,
			"239 "+first, "439 "+id)
	})
	t.Run("TAKETHIS without a Message-ID", func(t *testing.T) {
		ends(s.feed(), "TAKETHIS x\r\n"+block, "501 Expected a Message-ID")
	})
	t.Run("IHAVE", func(t *testing.T) {
		c := s.feed()
		c.do("IHAVE "+id, 335)
		ends(c, block, "437 Article rejected: invalid article framing, and its end is unclear")
	})
	t.Run("POST", func(t *testing.T) {
		c := s.readerLogin(281)
		c.do("POST", 340)
		ends(c, strings.Replace(block, "TAKETHIS "+hidden, "POST", 1), "441 Posting failed: invalid article framing, and its end is unclear")
	})
	if s.stored(hidden) || s.stored(id) {
		t.Error("something was stored")
	}
	s.feed().do("CHECK "+id, 238)
}

// The peer sends on while gonn has already answered. It must still get the answer,
// so that it does not send the article again: a connection that is closed with data
// unread may lose what was written last.
func TestThePeerGetsTheReplyToAnUnclearEnd(t *testing.T) {
	const id = "<unclear@example.net>"
	s := newTestSite(t, siteOptions{})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	server, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	s.service.Serve(server, true)
	if err := conn.SetDeadline(time.Now().Add(sessionWait)); err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, raw: conn, conn: conn, r: bufio.NewReader(conn)}
	c.handshake()
	c.expect(201)
	c.login(feedUser, feedSecret, 281)

	next := "TAKETHIS <next@example.net>\r\n" + wire(feedArticle("<next@example.net>", carriedGroup, strings.Repeat("text\r\n", 10000)))
	c.write("TAKETHIS " + id + "\r\n" + unclearEnd(id, next))
	c.expectLine("439 " + id)
	// A connection that has been reset refuses to write, at the latest the second time.
	for range 2 {
		time.Sleep(20 * time.Millisecond)
		c.write(next)
	}
	c.expectClosed()
	if s.stored("<next@example.net>") {
		t.Error("the article behind it was stored")
	}
}
