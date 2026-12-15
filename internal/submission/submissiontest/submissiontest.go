// Package submissiontest is a small mail submission server for tests. It
// listens on loopback inside the test process, offers STARTTLS with one
// certificate that all servers of the process share, takes one login, keeps
// the messages it gets, and can fail at a chosen stage.
//
// Only tests import it; the layer table in tests/layering_test.go puts it
// above the daemon, so an import from there fails the layering test.
package submissiontest

import (
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// The one login the server accepts.
const (
	Username = "submitter"
	Password = "fixture mail password"
)

// Stage is a point of a session at which Options can change what the server
// does: the reply to a command, or one of the two replies that answer no
// command.
type Stage string

const (
	Greeting Stage = "greeting"
	EHLO     Stage = "EHLO"
	STARTTLS Stage = "STARTTLS"
	AUTH     Stage = "AUTH"
	MAIL     Stage = "MAIL"
	RCPT     Stage = "RCPT"
	DATA     Stage = "DATA"
	// Text is the reply after the whole message arrived.
	Text Stage = "text"
	QUIT Stage = "QUIT"
)

// Options select how the server departs from one that accepts everything.
type Options struct {
	// NoSTARTTLS leaves STARTTLS out of the first EHLO reply. The server
	// still takes a login and a message without TLS, so a client that
	// sends them is caught by Commands.
	NoSTARTTLS bool
	// Extensions replaces the EHLO lines inside TLS, which are AUTH PLAIN,
	// 8BITMIME and SMTPUTF8 when it is nil.
	Extensions []string
	// Replies replaces the reply at a stage. A line break separates the
	// lines of a longer reply.
	Replies map[Stage]string
	// Drop closes the connection instead of replying at this stage.
	Drop Stage
	// Hold stops the session before the reply at this stage until Release.
	Hold Stage
}

// Message is a message the server took.
type Message struct {
	From, To string
	// Parameters is what follows the address in MAIL FROM, such as
	// BODY=8BITMIME.
	Parameters string
	// Text is the message as received, with the dot-stuffing undone.
	Text []byte
}

// Command is a command line the server got, and whether it came inside TLS.
type Command struct {
	Line string
	TLS  bool
}

// Server is a running test server.
type Server struct {
	// Address is the host:port to submit to; the certificate is valid for
	// its host.
	Address string
	// WrongNameAddress reaches the same server under a name its
	// certificate is not valid for.
	WrongNameAddress string

	options  Options
	listener net.Listener
	reached  chan struct{}
	released chan struct{}
	release  sync.Once
	sessions sync.WaitGroup

	mu       sync.Mutex
	closed   bool
	conns    map[net.Conn]bool
	messages []Message
	commands []Command
}

// Start runs a server until the test ends.
func Start(t testing.TB, options Options) *Server {
	t.Helper()
	if _, err := identity(); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{
		Address: listener.Addr().String(), options: options, listener: listener,
		WrongNameAddress: fmt.Sprintf("localhost:%d", listener.Addr().(*net.TCPAddr).Port),
		reached:          make(chan struct{}, 64), released: make(chan struct{}), conns: map[net.Conn]bool{},
	}
	s.sessions.Go(s.accept)
	t.Cleanup(s.close)
	return s
}

// Reached receives one value for each session that arrives at the Hold
// stage.
func (s *Server) Reached() <-chan struct{} { return s.reached }

// Release lets the held sessions, and all later ones, go on.
func (s *Server) Release() { s.release.Do(func() { close(s.released) }) }

// Messages returns the messages taken so far.
func (s *Server) Messages() []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Message(nil), s.messages...)
}

// Commands returns the command lines received so far, in order.
func (s *Server) Commands() []Command {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Command(nil), s.commands...)
}

// CA returns the PEM certificate a client must trust, the same for every
// server of the test process.
func CA() []byte {
	id, err := identity()
	if err != nil {
		panic(err)
	}
	return id.ca
}

type certificate struct {
	pair tls.Certificate
	ca   []byte
}

// identity makes the process's certificate, for 127.0.0.1 only.
var identity = sync.OnceValues(func() (certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return certificate{}, err
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "gonn test mail server"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IsCA: true, BasicConstraintsValid: true, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return certificate{}, err
	}
	return certificate{
		pair: tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key},
		ca:   pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
	}, nil
})

func (s *Server) accept() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = conn.Close()
			return
		}
		s.conns[conn] = true
		s.mu.Unlock()
		s.sessions.Go(func() {
			_ = (&session{Server: s, conn: conn, in: bufio.NewReader(conn)}).run()
			_ = conn.Close()
			s.mu.Lock()
			delete(s.conns, conn)
			s.mu.Unlock()
		})
	}
}

func (s *Server) close() {
	s.Release()
	_ = s.listener.Close()
	s.mu.Lock()
	s.closed = true
	for conn := range s.conns {
		_ = conn.Close()
	}
	s.mu.Unlock()
	s.sessions.Wait()
}

type session struct {
	*Server
	conn     net.Conn
	in       *bufio.Reader
	tls      bool
	loggedIn bool
}

var errDropped = errors.New("connection dropped")

// answer sends the reply at a stage: text, unless the options say otherwise.
// It returns the reply sent.
func (c *session) answer(stage Stage, text string) (string, error) {
	c.hold(stage)
	return c.send(stage, text)
}

// hold waits for Release if the options hold sessions at the stage.
func (c *session) hold(stage Stage) {
	if c.options.Hold == stage {
		c.reached <- struct{}{}
		<-c.released
	}
}

func (c *session) send(stage Stage, text string) (string, error) {
	if c.options.Drop == stage {
		return "", errDropped
	}
	text = c.replyAt(stage, text)
	_, err := c.conn.Write([]byte(strings.ReplaceAll(text, "\n", "\r\n") + "\r\n"))
	return text, err
}

func (c *session) replyAt(stage Stage, text string) string {
	if reply, ok := c.options.Replies[stage]; ok {
		return reply
	}
	return text
}

func (c *session) run() error {
	if _, err := c.answer(Greeting, "220 mail.test ESMTP"); err != nil {
		return err
	}
	var message Message
	for {
		line, err := c.in.ReadString('\n')
		if err != nil {
			return err
		}
		line = strings.TrimSuffix(line, "\r\n")
		c.mu.Lock()
		c.commands = append(c.commands, Command{Line: line, TLS: c.tls})
		c.mu.Unlock()
		verb, rest, _ := strings.Cut(line, " ")
		switch Stage(verb) {
		case EHLO:
			_, err = c.answer(EHLO, "250-mail.test\n250-"+strings.Join(append(c.extensions(), "ENHANCEDSTATUSCODES\n250 HELP"), "\n250-"))
		case STARTTLS:
			err = c.startTLS()
		case AUTH:
			err = c.login(rest)
		case MAIL:
			if !c.loggedIn {
				_, err = c.conn.Write([]byte("530 5.7.0 log in first\r\n"))
				break
			}
			message = Message{}
			message.From, message.Parameters = address(rest)
			_, err = c.answer(MAIL, "250 2.1.0 sender ok")
		case RCPT:
			message.To, _ = address(rest)
			_, err = c.answer(RCPT, "250 2.1.5 recipient ok")
		case DATA:
			var reply string
			if reply, err = c.answer(DATA, "354 go ahead"); err == nil && strings.HasPrefix(reply, "354") {
				err = c.take(message)
			}
		case QUIT:
			_, err = c.answer(QUIT, "221 2.0.0 bye")
			if err == nil {
				return nil
			}
		default:
			_, err = c.conn.Write([]byte("502 5.5.1 unknown command\r\n"))
		}
		if err != nil {
			return err
		}
	}
}

func (c *session) extensions() []string {
	if !c.tls && !c.options.NoSTARTTLS {
		return []string{"STARTTLS"}
	}
	if c.options.Extensions != nil {
		return c.options.Extensions
	}
	return []string{"AUTH PLAIN", "8BITMIME", "SMTPUTF8"}
}

func (c *session) startTLS() error {
	reply, err := c.answer(STARTTLS, "220 2.0.0 go ahead")
	if err != nil || !strings.HasPrefix(reply, "220") {
		return err
	}
	id, err := identity()
	if err != nil {
		return err
	}
	secure := tls.Server(c.conn, &tls.Config{Certificates: []tls.Certificate{id.pair}})
	if err := secure.Handshake(); err != nil {
		return err
	}
	c.conn, c.in, c.tls = secure, bufio.NewReader(secure), true
	return nil
}

// login checks AUTH PLAIN with an initial response. A refusal repeats the
// login and the password, as a careless server might.
func (c *session) login(arguments string) error {
	blob := strings.TrimPrefix(arguments, "PLAIN ")
	decoded, _ := base64.StdEncoding.DecodeString(blob)
	parts := strings.Split(string(decoded), "\x00")
	if len(parts) == 3 && parts[1] == Username && parts[2] == Password {
		reply, err := c.answer(AUTH, "235 2.7.0 logged in")
		c.loggedIn = strings.HasPrefix(reply, "235")
		return err
	}
	_, err := c.answer(AUTH, "535-5.7.8 wrong password "+parts[len(parts)-1]+"\n535 5.7.8 in "+blob)
	return err
}

// take reads a message and records it when the reply accepts it, before the
// reply goes out. A message before a dropped connection counts as taken.
func (c *session) take(message Message) error {
	for {
		line, err := c.in.ReadBytes('\n')
		if err != nil {
			return err
		}
		if bytes.Equal(line, []byte(".\r\n")) {
			break
		}
		message.Text = append(message.Text, bytes.TrimPrefix(line, []byte("."))...)
	}
	const accepted = "250 2.0.0 queued"
	c.hold(Text)
	if strings.HasPrefix(c.replyAt(Text, accepted), "2") {
		c.record(message)
	}
	_, err := c.send(Text, accepted)
	return err
}

func (s *Server) record(message Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = append(s.messages, message)
}

// address splits "FROM:<a@b> PARAMETERS" into the address and the rest.
func address(arguments string) (mailbox, parameters string) {
	_, rest, _ := strings.Cut(arguments, ":<")
	mailbox, parameters, _ = strings.Cut(rest, ">")
	return mailbox, strings.TrimSpace(parameters)
}
