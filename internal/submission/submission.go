// Package submission hands one message for one recipient to a mail
// submission server (RFC 6409): it connects, starts TLS with STARTTLS and
// verifies the server, logs in with AUTH PLAIN (RFC 4954), and sends the
// message. Without verified TLS it sends neither the password nor the
// message, and no setting changes that.
package submission

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"net"
	"net/smtp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// DefaultTimeout is the time limit for a whole submission when
	// Settings has none.
	DefaultTimeout = 30 * time.Second
	// MaxConcurrent is how many submissions a Submitter runs at once.
	MaxConcurrent = 4
	// quitWait is the longest wait for the reply to QUIT, after which
	// nothing can go wrong any more.
	quitWait = time.Second
	// maxReplyBytes bounds what is read from a server in one submission,
	// TLS included, so an endless reply cannot fill the memory.
	maxReplyBytes = 1 << 20
)

// Password is a password that prints as a placeholder, so settings can be
// logged without showing it.
type Password string

const hiddenPassword = "[hidden]"

func (Password) String() string               { return hiddenPassword }
func (Password) GoString() string             { return hiddenPassword }
func (Password) MarshalText() ([]byte, error) { return []byte(hiddenPassword), nil }

// Settings say where to submit and as whom. The zero value means that mail
// is off.
type Settings struct {
	// Address is the server's host:port. Its certificate must be valid for
	// the host.
	Address  string
	Username string
	Password Password
	// From is the envelope sender, a plain address. Its domain is the name
	// given in EHLO.
	From string
	// Timeout limits a whole submission, with the wait for a free place.
	// Zero selects DefaultTimeout.
	Timeout time.Duration
	// RootCAs are the authorities to trust; nil selects the system's.
	RootCAs *x509.CertPool
}

// Enabled reports whether the settings name a server.
func (s Settings) Enabled() bool { return s.Address != "" }

// Submitter runs submissions, at most MaxConcurrent at once. The settings
// come with each call, so a Submitter outlives a change of them.
type Submitter struct {
	places chan struct{}
}

// New returns a Submitter with all places free.
func New() *Submitter {
	return &Submitter{places: make(chan struct{}, MaxConcurrent)}
}

// Send submits text, a message with its header, to the address to. The text
// must consist of lines that end in CRLF and arrives unchanged; Send does
// the dot-stuffing. It returns nil once the server has taken the message,
// else an *Error.
func (s *Submitter) Send(ctx context.Context, settings Settings, to string, text []byte) error {
	if err := CheckAddress(to); err != nil {
		return &Error{Step: StepPrepare, Reason: "recipient: " + err.Error()}
	}
	if err := checkText(text); err != nil {
		return &Error{Step: StepPrepare, Reason: err.Error()}
	}
	return s.run(ctx, settings, func(c *connection) error { return c.deliver(to, text) })
}

// Check connects, starts TLS, logs in and leaves, without sending anything.
// Its error is an *Error.
func (s *Submitter) Check(ctx context.Context, settings Settings) error {
	return s.run(ctx, settings, func(*connection) error { return nil })
}

// run waits for a free place, opens a connection that has logged in, and
// calls use with it.
func (s *Submitter) run(ctx context.Context, settings Settings, use func(*connection) error) error {
	if !settings.Enabled() {
		return &Error{Step: StepPrepare, Reason: ErrOff.Error(), cause: ErrOff}
	}
	if err := CheckAddress(settings.From); err != nil {
		return &Error{Step: StepPrepare, Reason: "sender: " + err.Error()}
	}
	timeout := settings.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c := &connection{ctx: ctx, settings: settings}
	select {
	case s.places <- struct{}{}:
		defer func() { <-s.places }()
	case <-ctx.Done():
		return c.fail(StepWait, ctx.Err())
	}

	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", settings.Address)
	if err != nil {
		return c.fail(StepConnect, err)
	}
	defer conn.Close()
	// net/smtp knows no context: the deadline and closing the connection
	// end whatever it waits for.
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return c.fail(StepConnect, err)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	if err := c.open(&boundedConn{Conn: conn, left: maxReplyBytes}); err != nil {
		return err
	}
	if err := use(c); err != nil {
		return err
	}
	if limit := time.Now().Add(quitWait); limit.Before(deadline) {
		_ = conn.SetDeadline(limit)
	}
	_ = c.client.Quit()
	return nil
}

// connection is one connection to the server. It uses net/smtp for the
// protocol, but sends AUTH and MAIL itself: smtp.PlainAuth would trust a
// server on localhost without TLS, and Client.Mail names SMTPUTF8 for every
// message, which a later server may refuse.
type connection struct {
	ctx      context.Context
	settings Settings
	client   *smtp.Client
}

// open reads the greeting, starts TLS and logs in.
func (c *connection) open(conn net.Conn) error {
	host, _, err := net.SplitHostPort(c.settings.Address)
	if err != nil {
		return c.fail(StepConnect, err)
	}
	if c.client, err = smtp.NewClient(conn, host); err != nil {
		return c.fail(StepConnect, err)
	}
	_, domain, _ := strings.Cut(c.settings.From, "@")
	if err := c.client.Hello(domain); err != nil {
		return c.fail(StepConnect, err)
	}
	if offered, _ := c.client.Extension("STARTTLS"); !offered {
		return c.fail(StepTLS, errors.New("the server does not offer STARTTLS"))
	}
	if err := c.client.StartTLS(&tls.Config{ServerName: host, RootCAs: c.settings.RootCAs, MinVersion: tls.VersionTLS12}); err != nil {
		return c.fail(StepTLS, err)
	}
	if state, ok := c.client.TLSConnectionState(); !ok || !state.HandshakeComplete || len(state.VerifiedChains) == 0 {
		return c.fail(StepTLS, errors.New("the connection has no verified TLS"))
	}
	return c.login()
}

func (c *connection) login() error {
	offered, mechanisms := c.client.Extension("AUTH")
	plain := false
	for _, mechanism := range strings.Fields(mechanisms) {
		plain = plain || strings.EqualFold(mechanism, "PLAIN")
	}
	switch {
	case !offered:
		return c.fail(StepLogin, errors.New("the server does not offer AUTH PLAIN, or any other login"))
	case !plain:
		return c.fail(StepLogin, errors.New("the server does not offer AUTH PLAIN, only "+mechanisms))
	}
	if err := c.command(235, "AUTH PLAIN "+c.settings.plainResponse()); err != nil {
		return c.fail(StepLogin, err)
	}
	return nil
}

// plainResponse is the AUTH PLAIN initial response (RFC 4616).
func (s Settings) plainResponse() string {
	return base64.StdEncoding.EncodeToString([]byte("\x00" + s.Username + "\x00" + string(s.Password)))
}

// command sends a line and reads the reply, which must have the code want.
func (c *connection) command(want int, line string) error {
	id, err := c.client.Text.Cmd("%s", line)
	if err != nil {
		return err
	}
	c.client.Text.StartResponse(id)
	defer c.client.Text.EndResponse(id)
	_, _, err = c.client.Text.ReadResponse(want)
	return err
}

// deliver sends the message. Both addresses passed CheckAddress.
func (c *connection) deliver(to string, text []byte) error {
	parameters, err := c.bodyParameters(text)
	if err != nil {
		return c.fail(StepMessage, err)
	}
	if err := c.command(250, "MAIL FROM:<"+c.settings.From+">"+parameters); err != nil {
		return c.fail(StepSender, err)
	}
	if err := c.client.Rcpt(to); err != nil {
		return c.fail(StepRecipient, err)
	}
	data, err := c.client.Data()
	if err != nil {
		return c.fail(StepMessage, err)
	}
	if _, err := data.Write(text); err != nil {
		// Without the final dot the server takes nothing, so data must not
		// be closed here: Close would send the dot after half a message.
		return c.fail(StepMessage, err)
	}
	// Close sends the dot and reads the server's answer to the message.
	if err := data.Close(); err != nil {
		return c.failAfterText(err)
	}
	return nil
}

// bodyParameters returns the MAIL parameters the text needs: none for
// ASCII, BODY=8BITMIME for other bytes (RFC 6152), and also SMTPUTF8 when
// they are in the header (RFC 6531). It returns ErrEightBit if the server
// does not offer them.
func (c *connection) bodyParameters(text []byte) (string, error) {
	if !eightBit(text) {
		return "", nil
	}
	if offered, _ := c.client.Extension("8BITMIME"); !offered {
		return "", ErrEightBit
	}
	header := headerOf(text)
	if !eightBit(header) {
		return " BODY=8BITMIME", nil
	}
	if offered, _ := c.client.Extension("SMTPUTF8"); !offered || !utf8.Valid(header) {
		return "", ErrEightBit
	}
	return " BODY=8BITMIME SMTPUTF8", nil
}

// boundedConn is a connection that fails once it has read left bytes.
type boundedConn struct {
	net.Conn
	left int
}

var errTooMuch = errors.New("the server sent too much")

func (c *boundedConn) Read(p []byte) (int, error) {
	if c.left <= 0 {
		return 0, errTooMuch
	}
	n, err := c.Conn.Read(p[:min(len(p), c.left)])
	c.left -= n
	return n, err
}
