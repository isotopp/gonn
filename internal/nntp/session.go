package nntp

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/nntpwire"
	"github.com/isotopp/gonn/internal/peerflow"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/reader"
)

const (
	nntpCommandSize      = 512
	nntpIdleTime         = 3 * time.Minute
	nntpTLSHandshakeTime = 10 * time.Second
	maxFailedLogins      = 3

	// feedCapabilities are what CAPABILITIES gives a peer that may feed.
	feedCapabilities = "IHAVE\r\nSTREAMING\r\n"
	// feedUnavailable answers a peer whose inbound feed is paused or gone.
	feedUnavailable = "Inbound feed temporarily unavailable"

	// nntpLoginReplyTime bounds the reply to AUTHINFO PASS, which may come
	// after the login deadline (see loginReply).
	nntpLoginReplyTime = 10 * time.Second
	// nntpLateLoginTime is how long a login waits for a hashing slot if its
	// deadline passed while it waited for its turn and its delay.
	nntpLateLoginTime = 10 * time.Second
	// nntpLingerTime bounds lingeringClose. The client only has to read the
	// reply, one round trip away.
	nntpLingerTime = 2 * time.Second
)

type nntpSession struct {
	ctx     context.Context
	cancel  context.CancelFunc // Ends the session.
	service *Service
	// mode decides the commands the session runs, the accounts it logs
	// in with, and the service its log lines name.
	mode sessionMode
	// listener ends with the listener that accepted the session, which
	// ends a session in reader mode.
	listener context.Context
	// stops unregisters what ends the session in reader mode.
	stops          []func() bool
	conn           net.Conn
	reader         *bufio.Reader
	encrypted      bool
	login          string
	identity       peers.FeedIdentity
	readerIdentity reader.Identity
	readerGroup    string
	readerArticle  int64
	// legacy is the legacy peer that the session is from, by its address
	// and before TLS, else empty. It is no login: authenticated does not
	// know it, and it opens only the commands that needFeed marks. inbound
	// is nil if the peer is paused. leaveLegacy ends both for good.
	legacy    string
	inbound   *peerflow.InboundLink
	interrupt func()
	pipe      *replyPipeline
	failed    int
	loginBy   time.Time
	place     *place // Among the sessions of the service.
	// result is what the replies to the command said so far (counted).
	result counters.ReaderResult
	// disconnected stops the session from counting as one of who is connected
	// (Service.Connected). It may be called more than once.
	disconnected func()
}

// serveSession serves a session on conn, accepted by the listener whose
// context is listener. The session starts in transit mode and runs until
// the service closes; MODE READER also ties it to its listener and to
// reader mode (switchToReader). A session of a legacy peer names it in legacy.
// The session ends with ctx, which cancel ends.
func (s *Service) serveSession(ctx context.Context, cancel context.CancelFunc, listener context.Context, conn net.Conn, implicit bool, legacy legacyFeed, place *place) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	session := &nntpSession{
		ctx:       ctx,
		cancel:    cancel,
		mode:      transitMode,
		listener:  listener,
		service:   s,
		conn:      conn,
		reader:    bufio.NewReaderSize(conn, transitBufferSize),
		loginBy:   time.Now().Add(s.access.loginDeadline()),
		interrupt: func() { _ = conn.Close() },
		legacy:    legacy.peer,
		inbound:   legacy.link,
		place:     place,

		disconnected: func() {},
	}
	if session.feedsByAddress() {
		session.disconnected = s.connected.enter(s.connected.peers, legacy.peer)
	}
	defer func() {
		if session.inbound != nil {
			s.flow.DetachInbound(session.inbound)
		}
		session.disconnected()
	}()
	if err := conn.SetDeadline(session.loginBy); err != nil {
		return
	}
	if implicit {
		if err := session.secure(); err != nil {
			return
		}
	}
	// The greeting names no service: the mode is chosen after it.
	if err := session.reply(201, "gonn ready"); err != nil {
		return
	}
	defer func() {
		for _, stop := range session.stops {
			stop()
		}
	}()
	session.run()
}

// switchToReader answers MODE READER, in either mode and before TLS too.
// In transit mode before login it switches the session to reader mode
// while reader mode is on, and forgets a pending AUTHINFO USER; otherwise
// it answers 502 and the session ends (RFC 3977 §5.3.2, RFC 4643 §2.2). In
// reader mode it answers 200 or 201 and changes nothing. A session of a
// legacy peer has not logged in, and is one of anybody after the switch.
//
// The session keeps the read buffer it started with, transit's larger one:
// bytes may already be buffered when it switches.
func (s *nntpSession) switchToReader(args string) (bool, error) {
	if s.mode == readerMode {
		return s.modeReader("MODE", args)
	}
	readers, ok := s.service.readerModeSessions()
	switch {
	case !ok:
		return true, s.reply(502, "Transit service only")
	case s.authenticated():
		return true, s.reply(502, "Already logged in as a peer")
	}
	if refusal := s.leaveLegacy(); refusal != nil {
		return true, s.send(*refusal)
	}
	// Each ends the session at once if it has already ended.
	s.stops = append(s.stops, context.AfterFunc(readers, s.cancel), context.AfterFunc(s.listener, s.cancel))
	s.mode = readerMode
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
		if s.authenticated() || s.feedsByAddress() {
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
		stop, err := s.counted(command, strings.TrimLeft(args, " \t"))
		if errors.Is(err, nntpwire.ErrArticleEnd) {
			s.lingeringClose()
		}
		if stop || err != nil {
			return
		}
	}
}

// lingeringClose ends the session after the replies still to be written, and drops
// what the client sends for a short time. Closing a connection with data unread
// resets it, and the client could lose the reply that keeps it from sending an
// article again.
func (s *nntpSession) lingeringClose() {
	s.drainPipeline()
	conn, ok := s.conn.(interface{ CloseWrite() error })
	if !ok || s.conn.SetDeadline(time.Now().Add(nntpLingerTime)) != nil || conn.CloseWrite() != nil {
		return
	}
	_, _ = io.Copy(io.Discard, s.reader)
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

// authenticate checks a login's password. Several attempts for one name from
// one address wait for their turn first. The login failure counter may
// delay the attempt first, or refuse it with 481 without a password check
// when the address is locked out; a client cannot tell a lockout from a
// wrong password. The delay is waited without a hashing slot, and in full
// even past the login deadline: cutting it there would let a client skip it
// by sending its password late, and refusing would lock a name out, which
// the counter never does. The wait also goes on when the client has gone:
// a peer that gave up gets in the next time, since the login still succeeds
// and clears the count. That holds for the attempt whose turn it is and for
// the latest behind it. Others give way with 400, unchecked and uncounted, or
// what clients left behind would take the places before login of their address.
// A session that waited past its deadline is closed after its answer, unless
// it logged in.
func (s *nntpSession) authenticate(login, secret string) (bool, error) {
	failures := s.service.failures
	addr := remoteAddr(s.conn.RemoteAddr())
	account, service := loginguard.Peer(login), loginguard.Transit
	if s.mode == readerMode {
		account, service = loginguard.Reader(login), loginguard.ReaderNNTP
	}
	refuse := func() (bool, error) {
		failures.Count(service, loginguard.LockedOut, addr)
		return s.rejectLogin()
	}
	if _, lockedOut := failures.Check(addr, account); lockedOut {
		return refuse()
	}
	place := failures.JoinLatest(addr, account)
	defer place.Leave()
	select {
	case <-place.Ready():
	case <-place.Lost():
		return true, s.loginReply(400, "Authentication temporarily unavailable")
	case <-s.ctx.Done():
		return true, nil
	}
	// Those before it in line may have failed.
	delay, lockedOut := failures.Check(addr, account)
	if lockedOut {
		return refuse()
	}
	if !s.wait(delay) {
		return true, nil
	}
	// A login that finds every hashing slot busy waits for one, so a few
	// connections cannot lock out logins.
	free, ok := s.waitForHashSlot()
	if s.ctx.Err() != nil {
		if ok {
			free()
		}
		return true, nil
	}
	if !ok {
		failures.Count(service, loginguard.Busy, addr)
		return true, s.loginReply(400, "Authentication temporarily unavailable")
	}
	defer free()
	// Others from this address may have failed during the wait.
	if _, lockedOut := failures.Check(addr, account); lockedOut {
		return refuse()
	}
	fail := func() (bool, error) {
		loginguard.LogFailure(string(s.mode), login, addr, loginguard.Port(s.conn.LocalAddr()))
		failures.Failed(string(s.mode), login, addr)
		failures.Fail(addr, account)
		failures.Count(service, loginguard.Failed, addr)
		return s.rejectLogin()
	}
	if s.mode == readerMode {
		identity, ok := s.service.loginReader(login, secret)
		if !ok {
			return fail()
		}
		failures.Succeed(addr, account)
		failures.Count(service, loginguard.OK, addr)
		if refusal := s.place.logInReader(identity.AccountID(), s.service.access.sessionsPerReader()); refusal != nil {
			return s.refuseLogin(refusal)
		}
		s.readerIdentity = identity
		s.disconnected = s.service.connected.enter(s.service.connected.readers, identity.AccountID())
	} else {
		identity, ok := s.service.access.authenticateInbound(login, secret)
		if !ok {
			return fail()
		}
		failures.Succeed(addr, account)
		failures.Count(service, loginguard.OK, addr)
		if refusal := s.place.logInPeer(identity.Peer); refusal != nil {
			return s.refuseLogin(refusal)
		}
		s.inbound = s.service.flow.AttachInbound(identity, s.interrupt)
		if s.inbound == nil {
			return true, s.loginReply(400, feedUnavailable)
		}
		s.identity = identity
		s.disconnected = s.service.connected.enter(s.service.connected.peers, identity.Peer)
	}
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

// waitForHashSlot waits for one of the service's hashing slots, which the
// networks get in turn (loginguard.Slots), until the session's login deadline,
// or for nntpLateLoginTime if that has passed: a stranger who causes a long
// delay for a name must not keep its owner out by a short crowd at the slots.
// It returns the function that frees the slot, or false if the deadline passed
// or the session ended first.
func (s *nntpSession) waitForHashSlot() (func(), bool) {
	slot := s.service.auth.Join(remoteAddr(s.conn.RemoteAddr()))
	select {
	case <-slot.Ready():
		return slot.Leave, true
	default:
	}
	wait := time.Until(s.loginBy)
	if wait <= 0 {
		wait = nntpLateLoginTime
	}
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	select {
	case <-slot.Ready():
		return slot.Leave, true
	case <-deadline.C:
	case <-s.ctx.Done():
	}
	slot.Leave()
	return nil, false
}

// authenticated reports whether the session has logged in. A legacy peer
// never has.
func (s *nntpSession) authenticated() bool {
	return s.identity.Peer != "" || s.readerIdentity.Username() != ""
}

func (s *nntpSession) rejectLogin() (bool, error) {
	s.failed++
	return s.failed >= maxFailedLogins, s.loginReply(481, "Authentication rejected")
}

// refuseLogin answers a right password for which there is no place, and ends the
// session. It is 400, not 481: a newsreader that gets 481 asks for another
// password.
func (s *nntpSession) refuseLogin(refusal *nntpReply) (bool, error) {
	s.service.refusalLog.refused(s.conn.RemoteAddr(), refusal)
	if err := s.conn.SetWriteDeadline(time.Now().Add(nntpLoginReplyTime)); err != nil {
		return true, err
	}
	return true, s.send(*refusal)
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

// capabilities answers CAPABILITIES. It advertises MODE-READER in transit
// mode wherever MODE READER would switch, and READER in reader mode also
// before TLS (RFC 3977 §3.4.2). After STARTTLS, RFC 4642 §2.2.2 forbids
// MODE-READER. gonn lists it all the same: a newsreader that has not switched
// by then is refused with the right password, and nothing else tells it why.
// A legacy peer that may feed has the capabilities of a feed besides
// those of a session before TLS.
func (s *nntpSession) capabilities() error {
	extra := ""
	if !s.encrypted {
		extra = "STARTTLS\r\n"
		if s.feedsByAddress() {
			extra += feedCapabilities
		}
	} else if !s.authenticated() {
		extra = "AUTHINFO USER\r\n"
	} else if s.mode == transitMode {
		extra = feedCapabilities
	}
	switch {
	case s.mode == transitMode && !s.authenticated() && s.service.readerEnabled():
		extra += "MODE-READER\r\n"
	case s.mode == readerMode && !s.encrypted:
		extra += "READER\r\n"
	}
	if s.encrypted && s.mode == readerMode {
		extra += "READER\r\nHDR\r\nNEWNEWS\r\nOVER\r\n" + listCapability() + "\r\n"
		if _, ok := s.readerView(); ok {
			extra += "POST\r\n"
		}
	}
	if err := s.reply(101, "Capability list follows"); err != nil {
		return err
	}
	output := s.block()
	if _, err := output.WriteString("VERSION 2\r\n" + extra); err != nil {
		return err
	}
	return finishReaderBlock(output)
}

func (s *nntpSession) reply(code int, text string) error {
	return s.send(newReply(code, text))
}

func (s *nntpSession) send(reply nntpReply) error {
	if reply.code == 403 && s.result == counters.ReaderOK {
		s.result = counters.ReaderFailed // It is the reply to all that gonn itself fails at.
	}
	s.drainPipeline()
	return reply.write(s.conn)
}

// block is for the lines after a reply, which finishReaderBlock ends.
func (s *nntpSession) block() *bufio.Writer { return bufio.NewWriter(s.conn) }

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
