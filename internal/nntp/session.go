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
)

const (
	nntpCommandSize      = 512
	nntpLoginTime        = 20 * time.Second
	nntpIdleTime         = 3 * time.Minute
	nntpTLSHandshakeTime = 10 * time.Second
	maxFailedLogins      = 3

	// nntpLoginReplyTime bounds the reply to AUTHINFO PASS, which may come
	// after the login deadline (see loginReply).
	nntpLoginReplyTime = 10 * time.Second
)

type nntpSession struct {
	ctx            context.Context
	service        *Service
	conn           net.Conn
	reader         *bufio.Reader
	encrypted      bool
	login          string
	identity       peers.FeedIdentity
	readerIdentity readerIdentity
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

func (s *Service) serveSession(ctx context.Context, conn net.Conn, implicit bool, loggedIn func()) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	session := &nntpSession{
		ctx:       ctx,
		service:   s,
		conn:      conn,
		reader:    bufio.NewReaderSize(conn, s.readBufferSize()),
		loginBy:   time.Now().Add(nntpLoginTime),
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
	if err := session.reply(201, fmt.Sprintf("gonn %s ready", s.role)); err != nil {
		return
	}
	session.run()
	if session.inbound != nil {
		s.flow.DetachInbound(session.inbound)
	}
}

func (s *Service) readBufferSize() int {
	if s.role == TransitRole {
		return transitBufferSize
	}
	return nntpwire.BufferSize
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

func (s *nntpSession) command(command, args string) (bool, error) {
	switch command {
	case "CAPABILITIES":
		if keyword := strings.Trim(args, " \t"); keyword != "" && !validCapabilityKeyword(keyword) {
			return false, s.reply(501, "Invalid capability keyword")
		}
		return false, s.capabilities()
	case "QUIT":
		if args != "" {
			return false, s.reply(501, "QUIT takes no arguments")
		}
		return true, s.reply(205, "Connection closing")
	case "STARTTLS":
		if s.encrypted {
			return false, s.reply(502, "TLS is already active")
		}
		if args != "" {
			return false, s.reply(501, "STARTTLS takes no arguments")
		}
		// Any read-ahead bytes were sent before the TLS handshake. They
		// must never become commands on the authenticated stream.
		if s.reader.Buffered() != 0 {
			return true, s.reply(580, "Cannot initiate TLS")
		}
		if err := s.reply(382, "Continue with TLS negotiation"); err != nil {
			return true, err
		}
		return false, s.secure()
	}
	if !s.encrypted {
		return command == "TAKETHIS", s.reply(483, "Encryption required")
	}
	if command == "AUTHINFO" {
		return s.authInfo(args)
	}
	if s.service.role == ReaderRole {
		return s.readerCommand(command, args)
	}
	return s.transitCommand(command, args)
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
		loginguard.LogFailure(string(s.service.role), login, addr)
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
		loginguard.LogFailure(string(s.service.role), login, addr)
		failures.Fail(addr, login)
		return s.rejectLogin()
	}
	if s.service.role == ReaderRole {
		identity, ok := s.service.access.authenticateReader(login, secret)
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
	return s.identity.Peer != "" || s.readerIdentity.username != ""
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

func (s *nntpSession) capabilities() error {
	extra := ""
	if !s.encrypted {
		extra = "STARTTLS\r\n"
	} else if !s.authenticated() {
		extra = "AUTHINFO USER\r\n"
	} else if s.service.role == TransitRole {
		extra = "IHAVE\r\nSTREAMING\r\n"
	}
	if s.encrypted && s.service.role == ReaderRole {
		extra += "READER\r\nOVER\r\nLIST ACTIVE NEWSGROUPS OVERVIEW.FMT\r\n"
		if _, ok := s.service.access.readerAccess(s.readerIdentity); ok {
			extra += "POST\r\n"
		}
	}
	s.drainPipeline()
	_, err := fmt.Fprintf(s.conn, "101 Capability list follows\r\nVERSION 2\r\n%s.\r\n", extra)
	return err
}

func (s *nntpSession) transitCommand(command, args string) (bool, error) {
	switch command {
	case "MODE":
		variant, extra := nntpwire.SplitToken(args)
		if strings.EqualFold("STREAM", variant) {
			if strings.Trim(extra, " \t") != "" {
				return false, s.reply(501, "MODE STREAM takes no arguments")
			}
			if s.identity.Peer == "" {
				return false, s.reply(480, "Authentication required")
			}
			return false, s.reply(203, "Streaming permitted")
		}
	case "IHAVE", "CHECK", "TAKETHIS", "POST", "ARTICLE", "HEAD", "BODY", "STAT",
		"GROUP", "LISTGROUP", "NEXT", "LAST", "OVER", "HDR", "NEWNEWS":
		if s.identity.Peer == "" {
			return command == "TAKETHIS", s.reply(480, "Authentication required")
		}
	}
	switch command {
	case "IHAVE":
		if !s.service.flow.BeginInbound(s.inbound, true) {
			return true, s.reply(400, "Inbound feed temporarily unavailable")
		}
		defer s.service.flow.FinishInbound(s.inbound)
		return false, s.ihave(args)
	case "TAKETHIS":
		return s.pipelineTake(args)
	case "CHECK":
		return s.pipelineCheck(args)
	default:
		return false, s.reply(500, "Command unavailable")
	}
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
