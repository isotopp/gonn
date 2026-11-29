package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"gonn/internal/peers"
)

const (
	nntpBufferSize          = 4096
	nntpCommandSize         = 512
	transitLoginTime        = 20 * time.Second
	transitIdleTime         = 3 * time.Minute
	transitTLSHandshakeTime = 10 * time.Second
	maxFailedLogins         = 3
)

type nntpSession struct {
	service   *transitService
	conn      net.Conn
	reader    *bufio.Reader
	encrypted bool
	login     string
	identity  peers.FeedIdentity
	inbound   *inboundLink
	interrupt func()
	failed    int
	loginBy   time.Time
}

func (s *transitService) serveSession(conn net.Conn, implicit bool) {
	defer conn.Close()
	stop := context.AfterFunc(s.ctx, func() { _ = conn.Close() })
	defer stop()
	session := &nntpSession{
		service:   s,
		conn:      conn,
		reader:    bufio.NewReaderSize(conn, nntpBufferSize),
		loginBy:   time.Now().Add(transitLoginTime),
		interrupt: func() { _ = conn.Close() },
	}
	if err := conn.SetDeadline(session.loginBy); err != nil {
		return
	}
	if implicit {
		if err := session.secure(); err != nil {
			return
		}
	}
	if err := session.reply(201, "gonn transit ready"); err != nil {
		return
	}
	session.run()
	if session.inbound != nil {
		s.control.detachInbound(session.inbound)
	}
}

func (s *nntpSession) secure() error {
	ctx, cancel := context.WithTimeout(s.service.ctx, transitTLSHandshakeTime)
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
	for {
		deadline := s.loginBy
		if s.identity.Peer != "" {
			deadline = time.Now().Add(transitIdleTime)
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
		command, args := splitNNTPToken(payload)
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
	return s.transitCommand(command, args)
}

func (s *nntpSession) authInfo(args string) (bool, error) {
	if s.identity.Peer != "" {
		return false, s.reply(502, "Already authenticated")
	}
	action, argument := splitNNTPToken(args)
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
		select {
		case s.service.auth <- struct{}{}:
			defer func() { <-s.service.auth }()
		default:
			return true, s.reply(400, "Authentication temporarily unavailable")
		}
		identity, ok := s.service.authenticate(login, argument)
		if !ok {
			s.failed++
			return s.failed >= maxFailedLogins, s.reply(481, "Authentication rejected")
		}
		s.inbound = s.service.control.attachInbound(identity.Peer, s.interrupt)
		if s.inbound == nil {
			return true, s.reply(400, "Inbound feed temporarily unavailable")
		}
		s.identity = identity
		return false, s.reply(281, "Authentication accepted")
	default:
		return false, s.reply(501, "Expected AUTHINFO USER or PASS")
	}
}

func (s *nntpSession) capabilities() error {
	extra := ""
	if !s.encrypted {
		extra = "STARTTLS\r\n"
	} else if s.identity.Peer == "" {
		extra = "AUTHINFO USER\r\n"
	} else {
		extra = "IHAVE\r\nSTREAMING\r\n"
	}
	_, err := fmt.Fprintf(s.conn, "101 Capability list follows\r\nVERSION 2\r\n%s.\r\n", extra)
	return err
}

func (s *nntpSession) transitCommand(command, args string) (bool, error) {
	switch command {
	case "MODE":
		variant, extra := splitNNTPToken(args)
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
	case "IHAVE", "TAKETHIS":
		if !s.service.control.beginInbound(s.inbound, true) {
			return true, s.reply(400, "Inbound feed temporarily unavailable")
		}
		defer s.service.control.finishInbound(s.inbound)
		if command == "IHAVE" {
			return false, s.ihave(args)
		}
		return s.takeArticle(args)
	case "CHECK":
		if !s.service.control.beginInbound(s.inbound, false) {
			return true, s.reply(400, "Inbound feed temporarily unavailable")
		}
		return false, s.checkArticle(args)
	default:
		return false, s.reply(500, "Command unavailable")
	}
}

func (s *nntpSession) reply(code int, text string) error {
	_, err := fmt.Fprintf(s.conn, "%03d %s\r\n", code, text)
	return err
}

func splitNNTPToken(value string) (token, rest string) {
	if index := strings.IndexAny(value, " \t"); index >= 0 {
		return value[:index], value[index+1:]
	}
	return value, ""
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
