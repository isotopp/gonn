//go:build conformance

package conformance

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/nntpwire"
)

// maxBlock bounds a multi-line reply the client reads.
const maxBlock = 64 << 20

// Response is one status line: a three-digit code and the text after it.
type Response struct {
	Code int
	Text string
}

func (r Response) String() string {
	if r.Text == "" {
		return strconv.Itoa(r.Code)
	}
	return strconv.Itoa(r.Code) + " " + r.Text
}

// Client is an NNTP client session for the harness. Each call sets the
// connection deadline from the client's timeout.
type Client struct {
	conn     net.Conn
	reader   *bufio.Reader
	timeout  time.Duration
	Greeting Response
}

func newClient(conn net.Conn, timeout time.Duration) *Client {
	return &Client{conn: conn, reader: bufio.NewReaderSize(conn, nntpwire.BufferSize), timeout: timeout}
}

// DialTLS connects to a listener with implicit TLS and reads the greeting.
func DialTLS(address string, cfg *tls.Config, timeout time.Duration) (*Client, error) {
	dialer := &tls.Dialer{NetDialer: &net.Dialer{Timeout: timeout}, Config: cfg}
	conn, err := dialer.Dial("tcp", address)
	if err != nil {
		return nil, fmt.Errorf("connect %s: %w", address, err)
	}
	client := newClient(conn, timeout)
	if client.Greeting, err = client.readResponse(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("greeting from %s: %w", address, err)
	}
	return client, nil
}

// DialPlain connects without TLS and reads the greeting.
func DialPlain(address string, timeout time.Duration) (*Client, error) {
	conn, err := net.DialTimeout("tcp", address, timeout)
	if err != nil {
		return nil, fmt.Errorf("connect %s: %w", address, err)
	}
	client := newClient(conn, timeout)
	if client.Greeting, err = client.readResponse(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("greeting from %s: %w", address, err)
	}
	return client, nil
}

// DialSTARTTLS connects in plain text, reads the greeting, and starts TLS
// with STARTTLS (RFC 4642) before anything else is sent.
func DialSTARTTLS(address string, cfg *tls.Config, timeout time.Duration) (*Client, error) {
	client, err := DialPlain(address, timeout)
	if err != nil {
		return nil, err
	}
	response, err := client.StartTLS(cfg)
	if err == nil && response.Code != 382 {
		err = fmt.Errorf("STARTTLS: %s", response)
	}
	if err != nil {
		client.conn.Close()
		return nil, fmt.Errorf("%s: %w", address, err)
	}
	return client, nil
}

// StartTLS sends STARTTLS and, after 382, does the TLS handshake (RFC 4642
// section 2.2). Any other reply is returned without an error, and the
// session goes on in plain text.
func (c *Client) StartTLS(cfg *tls.Config) (Response, error) {
	response, err := c.Command("STARTTLS")
	if err != nil || response.Code != 382 {
		return response, err
	}
	secure := tls.Client(c.conn, cfg)
	secure.SetDeadline(time.Now().Add(c.timeout))
	if err := secure.Handshake(); err != nil {
		return response, fmt.Errorf("STARTTLS handshake: %w", err)
	}
	c.conn, c.reader = secure, bufio.NewReaderSize(secure, nntpwire.BufferSize)
	return response, nil
}

// ModeReader sends MODE READER (RFC 3977 section 5.3), and fails unless
// the reply is 200 or 201.
func (c *Client) ModeReader() error {
	response, err := c.Command("MODE READER")
	if err == nil && response.Code != 200 && response.Code != 201 {
		err = fmt.Errorf("MODE READER: %s", response)
	}
	return err
}

// Close sends QUIT, without waiting long for its reply, and closes the
// connection.
func (c *Client) Close() error {
	c.conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := c.conn.Write([]byte("QUIT\r\n")); err == nil {
		c.readResponse()
	}
	return c.conn.Close()
}

// Command sends one command line and reads its status line. A multi-line
// reply's data follows with ReadBlock or ReadLines.
func (c *Client) Command(line string) (Response, error) {
	if strings.ContainsAny(line, "\r\n") {
		return Response{}, errors.New("command line holds CR or LF")
	}
	return c.exchange([]byte(line + "\r\n"))
}

// Login sends AUTHINFO USER and, after 381, AUTHINFO PASS (RFC 4643
// section 2.3), and fails unless the reply is 281. Errors never hold the
// password.
func (c *Client) Login(user, password string) error {
	response, err := c.Command("AUTHINFO USER " + user)
	if err != nil {
		return fmt.Errorf("AUTHINFO USER %s: %w", user, err)
	}
	if response.Code == 381 {
		if response, err = c.Command("AUTHINFO PASS " + password); err != nil {
			return fmt.Errorf("AUTHINFO PASS for %s: %w", user, err)
		}
	}
	if response.Code != 281 {
		return fmt.Errorf("login as %s: %s", user, response)
	}
	return nil
}

// TakeThis sends TAKETHIS with the article in one write, as streaming
// peers do (RFC 4644 section 2.5), and reads the reply.
func (c *Client) TakeThis(messageID string, article []byte) (Response, error) {
	data := append([]byte("TAKETHIS "+messageID+"\r\n"), dotStuff(article)...)
	return c.exchange(data)
}

// Post sends POST and, after 340, the article (RFC 3977 section 6.3.1). The
// first reply is returned when it is not 340.
func (c *Client) Post(article []byte) (Response, error) {
	response, err := c.Command("POST")
	if err != nil || response.Code != 340 {
		return response, err
	}
	return c.SendBlock(article)
}

// SendBlock sends the article as a dot-stuffed data block and reads the
// reply.
func (c *Client) SendBlock(article []byte) (Response, error) {
	return c.exchange(dotStuff(article))
}

// ReadBlock reads the data of a multi-line reply up to the terminating
// line and returns it without the dot-stuffing.
func (c *Client) ReadBlock() ([]byte, error) {
	c.conn.SetDeadline(time.Now().Add(c.timeout))
	return nntpwire.ReadArticle(c.reader, maxBlock)
}

// ReadLines reads the data of a multi-line reply as lines without CRLF.
func (c *Client) ReadLines() ([]string, error) {
	block, err := c.ReadBlock()
	if err != nil || len(block) == 0 {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(string(block), "\r\n"), "\r\n"), nil
}

func (c *Client) exchange(data []byte) (Response, error) {
	c.conn.SetDeadline(time.Now().Add(c.timeout))
	if _, err := c.conn.Write(data); err != nil {
		return Response{}, err
	}
	return c.readResponse()
}

func (c *Client) readResponse() (Response, error) {
	c.conn.SetDeadline(time.Now().Add(c.timeout))
	line, err := c.reader.ReadString('\n')
	if err != nil {
		return Response{}, err
	}
	return parseResponse(strings.TrimRight(line, "\r\n"))
}

// parseResponse splits a status line into its code and text (RFC 3977
// section 3.2).
func parseResponse(line string) (Response, error) {
	code, text, _ := strings.Cut(line, " ")
	number, err := strconv.Atoi(code)
	if err != nil || len(code) != 3 {
		return Response{}, fmt.Errorf("invalid status line %q", line)
	}
	return Response{Code: number, Text: text}, nil
}

// dotStuff turns an article into a data block (RFC 3977 section 3.1.1): a
// "." goes before each line that starts with one, the last line gets CRLF
// if it has none, and the terminating line follows. Only CRLF ends a line.
func dotStuff(article []byte) []byte {
	var block bytes.Buffer
	block.Grow(len(article) + 8)
	for len(article) > 0 {
		line, rest, found := bytes.Cut(article, []byte("\r\n"))
		if len(line) > 0 && line[0] == '.' {
			block.WriteByte('.')
		}
		block.Write(line)
		block.WriteString("\r\n")
		article = rest
		if !found {
			break
		}
	}
	block.WriteString(".\r\n")
	return block.Bytes()
}
