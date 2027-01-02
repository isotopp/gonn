//go:build conformance

package conformance

import (
	"bufio"
	"crypto/tls"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/nntpwire"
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

// StartTLS returns a reply other than 382 without starting TLS, so the
// session goes on in plain text.
func TestStartTLSRefused(t *testing.T) {
	client, received := scriptedServer(t, "502 TLS is already active\r\n")
	response, err := client.StartTLS(nil)
	if err != nil || response.Code != 502 {
		t.Fatalf("StartTLS = %v, %v; want 502 and no error", response, err)
	}
	if got := <-received; got != "STARTTLS\r\n" {
		t.Fatalf("server received %q", got)
	}
}

func TestModeReader(t *testing.T) {
	for _, tc := range []struct {
		output string
		ok     bool
	}{
		{"200 Reader mode, posting permitted\r\n", true},
		{"201 Reader mode, posting prohibited\r\n", true},
		{"502 Transit service only\r\n", false},
	} {
		client, received := scriptedServer(t, tc.output)
		err := client.ModeReader()
		if (err == nil) != tc.ok {
			t.Errorf("%q: ModeReader = %v", tc.output, err)
		}
		if got := <-received; got != "MODE READER\r\n" {
			t.Errorf("server received %q", got)
		}
	}
}

// DialSTARTTLS starts TLS after the greeting, and the session goes on
// over it: here with MODE READER, as a reader sends it after STARTTLS.
func TestDialSTARTTLS(t *testing.T) {
	setup, err := loadSetup(writeSetupDir(t))
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := tls.LoadX509KeyPair(filepath.Join(setup.Dir, "site", "tls", "cert.pem"), filepath.Join(setup.Dir, "site", "tls", "key.pem"))
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	received := make(chan string, 2)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.Write([]byte("201 gonn ready\r\n"))
		line, _ := bufio.NewReader(conn).ReadString('\n')
		received <- line
		conn.Write([]byte("382 Continue with TLS negotiation\r\n"))
		secure := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{certificate}})
		line, _ = bufio.NewReader(secure).ReadString('\n')
		received <- line
		secure.Write([]byte("201 Reader mode, posting prohibited\r\n"))
	}()
	client, err := DialSTARTTLS(listener.Addr().String(), setup.GonnTLS, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if client.Greeting.Code != 201 {
		t.Errorf("greeting %s", client.Greeting)
	}
	if err := client.ModeReader(); err != nil {
		t.Fatal(err)
	}
	if first, second := <-received, <-received; first != "STARTTLS\r\n" || second != "MODE READER\r\n" {
		t.Fatalf("server received %q, then %q over TLS", first, second)
	}
}
