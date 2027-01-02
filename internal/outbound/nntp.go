package outbound

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/textproto"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/nntpwire"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/sitefile"
)

const (
	outboundConnectTimeout = 5 * time.Second
	// outboundLoginTimeout bounds the session until its login is accepted. The
	// peer may delay the login after failures, gonn for up to half a minute by
	// default, also past its own login deadline. Giving up before that helps
	// nobody: the next attempt waits as long.
	outboundLoginTimeout = time.Minute
	// outboundReplyTimeout bounds what comes before the first offer otherwise.
	outboundReplyTimeout = 10 * time.Second
	outboundOfferTimeout = 30 * time.Second
)

type outboundClient struct {
	conn       net.Conn
	reader     *bufio.Reader
	writer     *bufio.Writer
	stopCancel func() bool
	// offerTimeout is how long an offer waits for its answer.
	offerTimeout time.Duration

	// A streaming session reads replies on its own goroutine, so commands
	// can be written while earlier replies are still arriving.
	replies    chan streamReply
	readerDone chan struct{}
	closed     chan struct{}
	closeOnce  sync.Once
}

func dialOutbound(ctx context.Context, site string, agreement peers.Outbound) (*outboundClient, error) {
	tlsConfig, err := outboundTLSConfig(site, agreement)
	if err != nil {
		return nil, err
	}
	client, err := connectOutbound(ctx, agreement.Address)
	if err != nil {
		return nil, err
	}
	if err := client.login(ctx, tlsConfig, agreement); err != nil {
		client.close()
		return nil, err
	}
	return client, nil
}

// dialLegacy opens a session with a legacy peer, without TLS and a login. What
// the peer offers or asks for makes no difference.
func dialLegacy(ctx context.Context, agreement peers.LegacyOutbound) (*outboundClient, error) {
	client, err := connectOutbound(ctx, agreement.DialAddress())
	if dnsError, found := errors.AsType[*net.DNSError](err); found {
		// The log names the host as the operator does. The resolver may share
		// its error with others, so this is a copy.
		shown := *dnsError
		shown.Name = agreement.Host
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: &shown}
	}
	if err != nil {
		return nil, err
	}
	err = client.conn.SetDeadline(time.Now().Add(outboundReplyTimeout))
	if err == nil {
		err = client.greeting()
	}
	if err != nil {
		client.close()
		return nil, err
	}
	return client, nil
}

func connectOutbound(ctx context.Context, address string) (*outboundClient, error) {
	rawConn, err := (&net.Dialer{Timeout: outboundConnectTimeout}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	return &outboundClient{
		closed:       make(chan struct{}),
		offerTimeout: outboundOfferTimeout,
		conn:         rawConn,
		reader:       bufio.NewReaderSize(rawConn, nntpwire.BufferSize),
		writer:       bufio.NewWriter(rawConn),
		stopCancel:   context.AfterFunc(ctx, func() { _ = rawConn.Close() }),
	}, nil
}

func outboundTLSConfig(site string, agreement peers.Outbound) (*tls.Config, error) {
	host := agreement.TLSName
	if host == "" {
		var err error
		host, _, err = net.SplitHostPort(agreement.Address)
		if err != nil {
			return nil, err
		}
		host, _, _ = strings.Cut(host, "%")
	}
	cfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if agreement.TLSCA != "" {
		certificates, err := os.ReadFile(sitefile.Path(site, agreement.TLSCA))
		if err != nil {
			return nil, err
		}
		cfg.RootCAs = x509.NewCertPool()
		if !cfg.RootCAs.AppendCertsFromPEM(certificates) {
			return nil, errors.New("outbound TLS CA file has no supported PEM certificates")
		}
	}
	return cfg, nil
}

func (c *outboundClient) login(ctx context.Context, cfg *tls.Config, agreement peers.Outbound) error {
	if err := c.conn.SetDeadline(time.Now().Add(outboundLoginTimeout)); err != nil {
		return err
	}
	if agreement.TLSMode == peers.OutboundStartTLS {
		if err := c.greeting(); err != nil {
			return err
		}
		if err := c.command("STARTTLS"); err != nil {
			return err
		}
		code, _, err := c.response()
		if err != nil {
			return err
		}
		if code != 382 || c.reader.Buffered() != 0 {
			return fmt.Errorf("outbound STARTTLS negotiation refused or out of sync (status %d)", code)
		}
	}
	secured := tls.Client(c.conn, cfg)
	if err := secured.HandshakeContext(ctx); err != nil {
		return fmt.Errorf("verify downstream TLS: %w", err)
	}
	c.conn = secured
	c.reader.Reset(secured)
	c.writer.Reset(secured)
	if agreement.TLSMode != peers.OutboundStartTLS {
		if err := c.greeting(); err != nil {
			return err
		}
	}
	if err := c.authenticate(agreement); err != nil {
		return &stepError{counters.StepLogin, err}
	}
	return nil
}

func (c *outboundClient) greeting() error {
	code, _, err := c.response()
	if err != nil {
		return err
	}
	if code != 200 && code != 201 {
		return &statusError{"downstream greeting refused", code}
	}
	return nil
}

// authenticate sends the login, and only over TLS: no password crosses an
// unencrypted connection, whatever the caller did.
func (c *outboundClient) authenticate(agreement peers.Outbound) error {
	if _, secured := c.conn.(*tls.Conn); !secured {
		return errors.New("no login on a connection without TLS")
	}
	if err := c.command("AUTHINFO USER " + agreement.Username); err != nil {
		return err
	}
	code, _, err := c.response()
	if err != nil {
		return err
	}
	if code == 381 {
		if err := c.command("AUTHINFO PASS " + agreement.Password); err != nil {
			return err
		}
		code, _, err = c.response()
		if err != nil {
			return err
		}
	}
	if code != 281 {
		return fmt.Errorf("downstream authentication rejected (status %d)", code)
	}
	return nil
}

func (c *outboundClient) offerIHAVE(id string, prepare func() ([]byte, error)) (counters.DeliveryResult, error) {
	if err := c.conn.SetDeadline(time.Now().Add(c.offerTimeout)); err != nil {
		return counters.DeliveryDeferred, err
	}
	if err := c.command("IHAVE " + id); err != nil {
		return counters.DeliveryDeferred, err
	}
	code, _, err := c.response()
	if err != nil {
		return counters.DeliveryDeferred, err
	}
	switch code {
	case 435:
		return counters.DeliveryRefused, nil
	case 436:
		return counters.DeliveryDeferred, nil
	case 335:
		article, err := prepare()
		if err != nil {
			return counters.DeliveryDeferred, err
		}
		if article == nil {
			// The downstream is waiting for a data block. Close the session
			// rather than leave framing out of sync or transmit an expired body.
			return counters.DeliveryAborted, nil
		}
		if err := c.article(article); err != nil {
			return counters.DeliveryDeferred, err
		}
	default:
		return counters.DeliveryDeferred, &statusError{"unexpected downstream IHAVE response", code}
	}
	code, _, err = c.response()
	if err != nil {
		return counters.DeliveryDeferred, err
	}
	switch code {
	case 235:
		return counters.DeliveryAccepted, nil
	case 437:
		return counters.DeliveryRefused, nil
	case 436:
		return counters.DeliveryDeferred, nil
	default:
		return counters.DeliveryDeferred, &statusError{"unexpected downstream transfer response", code}
	}
}

func (c *outboundClient) command(line string) error {
	if _, err := c.writer.WriteString(line + "\r\n"); err != nil {
		return err
	}
	return c.writer.Flush()
}

func (c *outboundClient) article(raw []byte) error {
	dot := textproto.NewWriter(c.writer).DotWriter()
	if _, err := dot.Write(raw); err != nil {
		return err
	}
	return dot.Close()
}

func (c *outboundClient) response() (int, string, error) {
	line, err := c.reader.ReadSlice('\n')
	if err != nil {
		return 0, "", err
	}
	payload, valid := strings.CutSuffix(string(line), "\r\n")
	if !valid || len(payload) < 3 || (len(payload) > 3 && payload[3] != ' ') {
		return 0, "", errors.New("malformed downstream NNTP response")
	}
	code, err := strconv.Atoi(payload[:3])
	if err != nil || code < 100 || code > 599 {
		return 0, "", errors.New("invalid downstream NNTP response code")
	}
	if len(payload) == 3 {
		return code, "", nil
	}
	return code, payload[4:], nil
}

func (c *outboundClient) close() {
	c.closeOnce.Do(func() {
		close(c.closed)
		c.stopCancel()
		_ = c.conn.Close()
	})
}

// alive reports whether an idle connection can carry another command: the
// downstream has neither closed it nor sent anything unprompted. A read
// timeout leaves a TLS connection usable.
func (c *outboundClient) alive() bool {
	if c.replies != nil {
		// Between batches the reader holds nothing unless the downstream
		// closed the session or sent something unprompted.
		select {
		case <-c.readerDone:
			return false
		default:
			return len(c.replies) == 0
		}
	}
	if c.reader.Buffered() != 0 {
		return false
	}
	if err := c.conn.SetReadDeadline(time.Now().Add(time.Millisecond)); err != nil {
		return false
	}
	_, err := c.reader.Peek(1)
	var timeout net.Error
	return errors.As(err, &timeout) && timeout.Timeout()
}
