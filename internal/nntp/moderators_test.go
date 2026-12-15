package nntp_test

import (
	"testing"

	"gonn/internal/moderators"
	"gonn/internal/nntp"
)

// LIST MODERATORS of RFC 6048 §2.4: 215 with the list without its
// comments, an empty block for an empty list, 503 without one, 501 with
// an argument. Like the other reader commands it needs a login.
func TestReaderLISTMODERATORS(t *testing.T) {
	s := newTestSite(t, nntp.ReaderRole, siteOptions{})
	before := s.dial(true)
	before.do("LIST MODERATORS", 480)

	c := s.reader()
	c.exchange("LIST MODERATORS", "503 No moderators list")
	c.exchange("LIST MODERATORS local.*", "501 LIST MODERATORS takes no argument")

	publish := func(text string) {
		t.Helper()
		list, err := moderators.Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		settings := s.settings
		settings.Moderators = list
		s.access.Publish(settings)
	}
	publish("# The example of RFC 6048\nfoo.bar:announce@example.com\n\nlocal.*:%s@localhost\n*:%s@moderators.example.com\n")
	expectLines(t, c.doBlock("list moderators", "215 Moderators list follows"),
		"foo.bar:announce@example.com", "local.*:%s@localhost", "*:%s@moderators.example.com")
	c.exchange("LIST MODERATORS local.*", "501 LIST MODERATORS takes no argument")

	publish("# nothing yet\n")
	expectLines(t, c.doBlock("LIST MODERATORS", "215 Moderators list follows"))
}
