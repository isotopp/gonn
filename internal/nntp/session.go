package nntp

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"gonn/internal/loginguard"
	"gonn/internal/nntpwire"
	"gonn/internal/peerflow"
	"gonn/internal/peers"
	"gonn/internal/reader"
)

const (
	nntpCommandSize      = 512
	nntpIdleTime         = 3 * time.Minute
	nntpTLSHandshakeTime = 10 * time.Second
	maxFailedLogins      = 3

	// nntpLoginReplyTime bounds the reply to AUTHINFO PASS, which may come
	// after the login deadline (see loginReply).
	nntpLoginReplyTime = 10 * time.Second
)

type nntpSession struct {
	ctx     context.Context
	cancel  context.CancelFunc // Ends the session.
	service *Service
	// mode is TransitRole or ReaderRole: the commands the session runs,
	// the accounts it logs in with, and the service its log lines name.
	mode Role
	// listener ends with the listener that accepted the session, which
	// ends a session in reader mode.
	listener context.Context
	// stops unregisters what ends the session in reader mode.
	stops          []func() bool
	conn           net.Conn
	reader         *bufio.Reader
	encrypted      bool
	startedTLS     bool // TLS came with STARTTLS, not implicitly.
	login          string
	identity       peers.FeedIdentity
	readerIdentity reader.Identity
	readerGroup    string
	readerArticle  int64
	inbound        *peerflow.InboundLink
	interrupt      func()
	pipe           *replyPipeline
	failed         int
	loginBy        time.Time
	// loggedIn stops the session from counting as one that has not
	// logged in.
	loggedIn func()
}

// serveSession serves a session on conn, accepted by the listener whose
// context is listener. A transit session runs until the service closes, a
// reader session until its listener closes; one of the switching service
// starts as a transit session.
func (s *Service) serveSession(listener context.Context, conn net.Conn, implicit bool, loggedIn func()) {
	defer conn.Close()
	base, mode := s.ctx, s.role
	switch s.role {
	case ReaderRole:
		base = listener
	case SwitchingRole:
		mode = TransitRole
	}
	ctx, cancel := context.WithCancel(base)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	session := &nntpSession{
		ctx:       ctx,
		cancel:    cancel,
		mode:      mode,
		listener:  listener,
		service:   s,
		conn:      conn,
		reader:    bufio.NewReaderSize(conn, s.readBufferSize()),
		loginBy:   time.Now().Add(s.access.loginDeadline()),
		interrupt: func() { _ = conn.Close() },
		loggedIn:  loggedIn,
	}
	if err := conn.SetDeadline(session.loginBy); err != nil {
		return
	}
	if implicit {
		if err := session.secure(); err != nil {
			return
		}
	}
	if err := session.reply(201, s.greeting()); err != nil {
		return
	}
	defer func() {
		for _, stop := range session.stops {
			stop()
		}
	}()
	session.run()
	if session.inbound != nil {
		s.flow.DetachInbound(session.inbound)
	}
}

// greeting is the text of the 201 greeting. The switching service names
// no service: the mode is chosen after it.
func (s *Service) greeting() string {
	if s.role == SwitchingRole {
		return "gonn ready"
	}
	return fmt.Sprintf("gonn %s ready", s.role)
}

// readBufferSize is the size of a session's read buffer. A session of the
// switching service keeps transit's larger buffer after MODE READER:
// bytes may already be buffered when it switches.
func (s *Service) readBufferSize() int {
	if s.role == ReaderRole {
		return nntpwire.BufferSize
	}
	return transitBufferSize
}

// switchToReader answers MODE READER on the switching service. In transit mode
// before login it switches the session to reader mode while reader mode
// is on, and forgets a pending AUTHINFO USER; otherwise it answers 502 and
// the session ends (RFC 3977 §5.3.2, RFC 4643 §2.2). In reader mode it
// answers as the reader service does.
func (s *nntpSession) switchToReader(args string) (bool, error) {
	if s.mode == ReaderRole {
		return s.modeReader("MODE", args)
	}
	readers, ok := s.service.readerModeSessions()
	switch {
	case !ok:
		return true, s.reply(502, "Transit service only")
	case s.authenticated():
		return true, s.reply(502, "Already logged in as a peer")
	}
	// Each ends the session at once if it has already ended.
	s.stops = append(s.stops, context.AfterFunc(readers, s.cancel), context.AfterFunc(s.listener, s.cancel))
	s.mode = ReaderRole
	s.login = ""
	return false, s.reply(201, "Reader mode, posting prohibited")
}

func (s *nntpSession) secure() error {
	ctx, cancel := context.WithTimeout(s.ctx, nntpTLSHandshakeTime)
	defer cancel()
	secured := tls.Server(s.conn, s.service.tls)
	if err := secured.HandshakeContext(ctx); err != nil {
		return err
	}
	s.conn = secured
	s.reader.Reset(secured)
	s.encrypted = true
	s.login = ""
	return nil
}

func (s *nntpSession) run() {
	defer s.drainPipeline()
	for {
		deadline := s.loginBy
		if s.authenticated() {
			deadline = time.Now().Add(nntpIdleTime)
		}
		if err := s.conn.SetDeadline(deadline); err != nil {
			return
		}
		line, err := s.reader.ReadSlice('\n')
		if err != nil {
			if errors.Is(err, bufio.ErrBufferFull) {
				_ = s.reply(501, "Command too long")
			}
			return
		}
		payload, terminated := strings.CutSuffix(string(line), "\r\n")
		command, args := nntpwire.SplitToken(payload)
		command = strings.ToUpper(command)
		if !terminated || strings.ContainsAny(payload, "\x00\r\n") {
			if s.reply(501, "Invalid command line") != nil || command == "TAKETHIS" {
				return
			}
			continue
		}
		if len(line) > nntpCommandSize && command != "AUTHINFO" {
			if s.reply(501, "Command too long") != nil || command == "TAKETHIS" {
				return
			}
			continue
		}
		stop, err := s.command(command, strings.TrimLeft(args, " \t"))
		if stop || err != nil {
			return
		}
	}
}

func (s *nntpSession) authInfo(args string) (bool, error) {
	if s.authenticated() {
		return false, s.reply(502, "Already authenticated")
	}
	action, argument := nntpwire.SplitToken(args)
	switch strings.ToUpper(action) {
	case "USER":
		name := strings.TrimSpace(argument)
		if name == "" || strings.ContainsAny(name, " \t") || len(name) > 255 {
			s.login = ""
			return false, s.reply(501, "Expected an authentication username")
		}
		s.login = name
		return false, s.reply(381, "Password required")
	case "PASS":
		if s.login == "" {
			return false, s.reply(482, "Send AUTHINFO USER first")
		}
		login := s.login
		s.login = ""
		if argument == "" {
			return false, s.reply(501, "Expected an authentication password")
		}
		return s.authenticate(login, argument)
	default:
		return false, s.reply(501, "Expected AUTHINFO USER or PASS")
	}
}

// authenticate checks a login's password. The login failure counter may
// delay the attempt first, or refuse it with 481 without a password check
// when the address is locked out; a client cannot tell a lockout from a
// wrong password. The delay is waited without a hashing slot, and in full
// even past the login deadline: cutting it there would let a client skip it
// by sending its password late, and refusing would lock a name out, which
// the counter never does. A session that waited past its deadline is closed
// after its answer, unless it logged in.
func (s *nntpSession) authenticate(login, secret string) (bool, error) {
	failures := s.service.failures
	addr := remoteAddr(s.conn.RemoteAddr())
	delay, lockedOut := failures.Check(addr, login)
	if lockedOut {
		loginguard.LogFailure(string(s.mode), login, addr)
		return s.rejectLogin()
	}
	if !s.wait(delay) {
		return true, nil
	}
	// A login that finds every hashing slot busy waits for one until
	// its login deadline, so a few connections cannot lock out logins.
	free, ok := s.waitForHashSlot()
	if !ok {
		return true, s.loginReply(400, "Authentication temporarily unavailable")
	}
	defer free()
	fail := func() (bool, error) {
		loginguard.LogFailure(string(s.mode), login, addr)
		failures.Fail(addr, login)
		return s.rejectLogin()
	}
	if s.mode == ReaderRole {
		identity, ok := s.service.loginReader(login, secret)
		if !ok {
			return fail()
		}
		failures.Succeed(addr, login)
		s.readerIdentity = identity
	} else {
		identity, ok := s.service.access.authenticateInbound(login, secret)
		if !ok {
			return fail()
		}
		failures.Succeed(addr, login)
		s.inbound = s.service.flow.AttachInbound(identity.Peer, s.interrupt)
		if s.inbound == nil {
			return true, s.loginReply(400, "Inbound feed temporarily unavailable")
		}
		s.identity = identity
	}
	s.loggedIn()
	return false, s.loginReply(281, "Authentication accepted")
}

// wait waits for d, or until the session ends, and reports whether d
// passed.
func (s *nntpSession) wait(d time.Duration) bool {
	if d <= 0 {
		return true
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-s.ctx.Done():
		return false
	}
}

// waitForHashSlot waits for one of the service's hashing slots until the
// session's login deadline. It returns the function that frees the slot, or
// false if the deadline passed or the session ended first.
func (s *nntpSession) waitForHashSlot() (func(), bool) {
	free := func() { <-s.service.auth }
	select {
	case s.service.auth <- struct{}{}:
		return free, true
	default:
	}
	deadline := time.NewTimer(time.Until(s.loginBy))
	defer deadline.Stop()
	select {
	case s.service.auth <- struct{}{}:
		return free, true
	case <-deadline.C:
		return nil, false
	case <-s.ctx.Done():
		return nil, false
	}
}

func (s *nntpSession) authenticated() bool {
	return s.identity.Peer != "" || s.readerIdentity.Username() != ""
}

func (s *nntpSession) rejectLogin() (bool, error) {
	s.failed++
	return s.failed >= maxFailedLogins, s.loginReply(481, "Authentication rejected")
}

// loginReply answers AUTHINFO PASS. The answer may come after the login
// deadline, once the login has waited for a hashing slot and hashed, so it
// gets a write deadline of its own.
func (s *nntpSession) loginReply(code int, text string) error {
	if err := s.conn.SetWriteDeadline(time.Now().Add(nntpLoginReplyTime)); err != nil {
		return err
	}
	return s.reply(code, text)
}

// capabilities answers CAPABILITIES. The switching service advertises
// MODE-READER in transit mode while MODE READER would switch, but not after
// a successful STARTTLS (RFC 4642 §2.2.2), and READER in reader mode also
// before TLS (RFC 3977 §3.4.2).
func (s *nntpSession) capabilities() error {
	extra := ""
	if !s.encrypted {
		extra = "STARTTLS\r\n"
	} else if !s.authenticated() {
		extra = "AUTHINFO USER\r\n"
	} else if s.mode == TransitRole {
		extra = "IHAVE\r\nSTREAMING\r\n"
	}
	if s.service.role == SwitchingRole {
		switch {
		case s.mode == TransitRole && !s.authenticated() && !s.startedTLS && s.service.readerEnabled():
			extra += "MODE-READER\r\n"
		case s.mode == ReaderRole && !s.encrypted:
			extra += "READER\r\n"
		}
	}
	if s.encrypted && s.mode == ReaderRole {
		extra += "READER\r\nHDR\r\nNEWNEWS\r\nOVER\r\n" + listCapability() + "\r\n"
		if _, ok := s.readerView(); ok {
			extra += "POST\r\n"
		}
	}
	s.drainPipeline()
	_, err := fmt.Fprintf(s.conn, "101 Capability list follows\r\nVERSION 2\r\n%s.\r\n", extra)
	return err
}

func (s *nntpSession) reply(code int, text string) error {
	s.drainPipeline()
	_, err := fmt.Fprintf(s.conn, "%03d %s\r\n", code, text)
	return err
}

// RFC 3977 §9.8 defines a capability keyword as a letter followed by
// at least two letters, digits, dots, or hyphens.
func validCapabilityKeyword(value string) bool {
	isLetter := func(c byte) bool { return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' }
	if len(value) < 3 || !isLetter(value[0]) {
		return false
	}
	for i := 1; i < len(value); i++ {
		c := value[i]
		if !isLetter(c) && !(c >= '0' && c <= '9') && c != '.' && c != '-' {
			return false
		}
	}
	return true
}
