//go:build conformance

package conformance

import (
	"bufio"
	"net"
	"strings"
	"testing"
	"time"

	"gonn/internal/nntpwire"
)

// RFC 3977 section 3.1.1: a line of a data block that starts with "." gets
// another "." in front, and the block ends with a line holding only ".".
func TestDotStuff(t *testing.T) {
	for _, tc := range []struct{ name, article, want string }{
		{"empty", "", ".\r\n"},
		{"plain", "Subject: x\r\n\r\nbody\r\n", "Subject: x\r\n\r\nbody\r\n.\r\n"},
		{"leading dot", "Subject: x\r\n\r\n.hidden\r\n", "Subject: x\r\n\r\n..hidden\r\n.\r\n"},
		{"lone dot", "Subject: x\r\n\r\n.\r\nafter\r\n", "Subject: x\r\n\r\n..\r\nafter\r\n.\r\n"},
		{"two dots", "..\r\n", "...\r\n.\r\n"},
		{"first line", ".first\r\n", "..first\r\n.\r\n"},
		{"dot inside a line", "a.b\r\n. \r\n", "a.b\r\n.. \r\n.\r\n"},
		{"no final CRLF", "Subject: x\r\n\r\n.last", "Subject: x\r\n\r\n..last\r\n.\r\n"},
		{"bare LF is not a line end", "a\n.b\r\n", "a\n.b\r\n.\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := string(dotStuff([]byte(tc.article))); got != tc.want {
				t.Fatalf("dotStuff(%q) = %q, want %q", tc.article, got, tc.want)
			}
		})
	}
}

// What dotStuff writes, the server's reader gives back unchanged.
func TestDotStuffRoundTripsThroughReadArticle(t *testing.T) {
	article := "Subject: x\r\n\r\n.\r\n..\r\n.a\r\nb.\r\n"
	reader := bufio.NewReader(strings.NewReader(string(dotStuff([]byte(article)))))
	raw, err := nntpwire.ReadArticle(reader, 1<<20)
	if err != nil || string(raw) != article {
		t.Fatalf("ReadArticle = %q, %v; want %q", raw, err, article)
	}
}

// scriptedServer writes output to the client and records what the client
// sends, so a test can check one exchange.
func scriptedServer(t *testing.T, output string) (*Client, <-chan string) {
	t.Helper()
	clientConn, serverConn := net.Pipe()
	t.Cleanup(func() { clientConn.Close(); serverConn.Close() })
	received := make(chan string, 1)
	go func() {
		reader := bufio.NewReader(serverConn)
		line, _ := reader.ReadString('\n')
		received <- line
		serverConn.Write([]byte(output))
	}()
	return newClient(clientConn, 5*time.Second), received
}

// RFC 3977 section 3.1.1: a multi-line reply ends with ".", and lines that
// start with "." are dot-stuffed.
func TestCommandAndReadBlock(t *testing.T) {
	client, received := scriptedServer(t, "215 list follows\r\nlocal.one 2 1 y\r\n..dotted 1 1 y\r\n.\r\n211 next\r\n")
	response, err := client.Command("LIST ACTIVE")
	if err != nil {
		t.Fatal(err)
	}
	if got := <-received; got != "LIST ACTIVE\r\n" {
		t.Fatalf("server received %q", got)
	}
	if response.Code != 215 || response.Text != "list follows" {
		t.Fatalf("response = %+v", response)
	}
	lines, err := client.ReadLines()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"local.one 2 1 y", ".dotted 1 1 y"}; strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Fatalf("lines = %q, want %q", lines, want)
	}
	next, err := client.readResponse()
	if err != nil || next.Code != 211 {
		t.Fatalf("next response = %+v, %v; want the 211 after the block", next, err)
	}
}

func TestReadBlockKeepsLinesLongerThanTheBuffer(t *testing.T) {
	long := strings.Repeat("x", 3*nntpwire.BufferSize)
	client, _ := scriptedServer(t, "220 0 <a@b>\r\nSubject: x\r\n\r\n"+long+"\r\n.\r\n")
	if _, err := client.Command("ARTICLE <a@b>"); err != nil {
		t.Fatal(err)
	}
	block, err := client.ReadBlock()
	if err != nil {
		t.Fatal(err)
	}
	if want := "Subject: x\r\n\r\n" + long + "\r\n"; string(block) != want {
		t.Fatalf("block has %d bytes, want %d", len(block), len(want))
	}
}

func TestReadBlockFailsWithoutTerminator(t *testing.T) {
	client, _ := scriptedServer(t, "215 list follows\r\nlocal.one 2 1 y\r\n")
	if _, err := client.Command("LIST"); err != nil {
		t.Fatal(err)
	}
	go func() { time.Sleep(100 * time.Millisecond); client.conn.Close() }()
	if _, err := client.ReadBlock(); err == nil {
		t.Fatal("ReadBlock succeeded without the terminating line")
	}
}

func TestResponseParsing(t *testing.T) {
	for _, tc := range []struct {
		line string
		code int
		text string
		ok   bool
	}{
		{"200 hello there", 200, "hello there", true},
		{"205", 205, "", true},
		{"20 short", 0, "", false},
		{"abc text", 0, "", false},
		{"2000 long", 0, "", false},
	} {
		response, err := parseResponse(tc.line)
		if (err == nil) != tc.ok || response.Code != tc.code || response.Text != tc.text {
			t.Errorf("parseResponse(%q) = %+v, %v", tc.line, response, err)
		}
	}
}
