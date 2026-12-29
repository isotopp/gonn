package nntp

import (
	"bufio"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"gonn/internal/nntpwire"
	"gonn/internal/reader"
)

// The command tables below are what a session dispatches on, and what HELP
// lists (RFC 3977 §7.2), so HELP cannot drift from what works. A command a
// table does not hold answers 500, or 483 before TLS.
//
// To add a command, add one line to the table of its mode, or to
// sharedCommands for both: the command word in upper case, its usage line
// for HELP (RFC 3977 syntax), what the session needs first, and the
// handler. Commands that take a reader's view of the groups wrap their
// handler in readerBrowse. Remove the word from loginFirst if it is there.
// A LIST keyword is one line in listKeywords instead; CAPABILITIES and
// HELP list it from there. TestHELPListsTheCommandsTheServiceRuns checks
// that HELP lists exactly the commands that run.

// need is how far a session must have come before a command runs.
type need uint8

const (
	// needNothing commands run before TLS.
	needNothing need = iota
	// needTLS commands answer 483 before TLS.
	needTLS
	// needLogin commands answer 483 before TLS and 480 before login.
	needLogin
	// needFeed commands are as needLogin, but a legacy peer may run them
	// before TLS. No command that reads articles or groups, or takes a
	// password, may have it.
	needFeed
)

// commandEntry is one command of a mode. The handler reports whether the
// session ends after it.
type commandEntry struct {
	name  string
	usage string // HELP lines, separated by newlines; none if empty.
	need  need
	run   func(s *nntpSession, command, args string) (bool, error)
}

var sharedCommands = []commandEntry{
	{"AUTHINFO", "AUTHINFO USER name|PASS password", needTLS, (*nntpSession).authInfoCommand},
	{"CAPABILITIES", "CAPABILITIES [keyword]", needNothing, (*nntpSession).capabilitiesCommand},
	{"HELP", "HELP", needNothing, (*nntpSession).help},
	{"QUIT", "QUIT", needNothing, (*nntpSession).quit},
	{"STARTTLS", "STARTTLS", needNothing, (*nntpSession).startTLS},
}

var transitCommands = []commandEntry{
	{"CHECK", "CHECK message-id", needFeed, (*nntpSession).check},
	{"HEAD", "HEAD message-id", needLogin, (*nntpSession).transitArticle},
	{"IHAVE", "IHAVE message-id", needFeed, (*nntpSession).ihaveCommand},
	{"MODE", "MODE STREAM", needFeed, (*nntpSession).modeStream},
	{"STAT", "STAT message-id", needLogin, (*nntpSession).transitArticle},
	{"TAKETHIS", "TAKETHIS message-id", needFeed, (*nntpSession).takeThis},
}

var readerCommands = []commandEntry{
	{"ARTICLE", "ARTICLE [message-id|number]", needLogin, readerBrowse((*nntpSession).retrieveArticle)},
	{"BODY", "BODY [message-id|number]", needLogin, readerBrowse((*nntpSession).retrieveArticle)},
	{"DATE", "DATE", needLogin, (*nntpSession).date},
	{"GROUP", "GROUP group", needLogin, readerBrowse((*nntpSession).selectReaderGroup)},
	{"HDR", "HDR field [message-id|range]", needLogin, readerBrowse((*nntpSession).readerHeaders)},
	{"HEAD", "HEAD [message-id|number]", needLogin, readerBrowse((*nntpSession).retrieveArticle)},
	{"LAST", "LAST", needLogin, readerBrowse((*nntpSession).moveArticle)},
	{"LIST", listUsage(), needLogin, readerBrowse((*nntpSession).listReaderGroups)},
	{"LISTGROUP", "LISTGROUP [group [range]]", needLogin, readerBrowse((*nntpSession).selectReaderGroup)},
	// MODE READER itself is modeReaderCommand. This entry answers the
	// other MODE lines, 483 before TLS and 501 after.
	{"MODE", "", needTLS, (*nntpSession).modeReader},
	{"NEWGROUPS", "NEWGROUPS date time [GMT]", needLogin, readerBrowse((*nntpSession).newgroups)},
	{"NEWNEWS", "NEWNEWS wildmat date time [GMT]", needLogin, readerBrowse((*nntpSession).newnews)},
	{"NEXT", "NEXT", needLogin, readerBrowse((*nntpSession).moveArticle)},
	{"OVER", "OVER [message-id|range]", needLogin, readerBrowse((*nntpSession).readerOverview)},
	{"POST", "POST", needLogin, (*nntpSession).post},
	{"STAT", "STAT [message-id|number]", needLogin, readerBrowse((*nntpSession).retrieveArticle)},
	{"XHDR", "XHDR field [message-id|range]", needLogin, readerBrowse((*nntpSession).readerHeaders)},
	{"XOVER", "XOVER [range]", needLogin, readerBrowse((*nntpSession).readerOverview)},
	{"XPAT", "XPAT field message-id|range pattern [pattern ...]", needLogin, readerBrowse((*nntpSession).readerSearch)},
}

// modeReaderCommand is MODE READER, which command runs before the tables
// in both modes, before TLS too (switchToReader). HELP lists it where it
// does not answer 502: in reader mode, and in transit mode before login
// while reader mode is on.
var modeReaderCommand = commandEntry{"MODE", "MODE READER", needNothing, nil}

// loginFirst are commands a mode does not offer that answer 480 before
// login rather than 500, so a client learns nothing about the service
// before it logs in. After login they answer 500. HELP does not list them.
var loginFirst = map[sessionMode][]string{
	transitMode: {"ARTICLE", "BODY", "GROUP", "HDR", "LAST", "LISTGROUP", "NEWNEWS", "NEXT", "OVER", "POST"},
}

// stateSteps are the commands that take a session to its next state. They
// answer 502 after that, so HELP lists each only in the state it needs.
var stateSteps = []string{"AUTHINFO", "STARTTLS"}

// commandSets holds each mode's commands, sorted by name. It is filled
// once at start: the handlers refer back to it through HELP.
var commandSets = map[sessionMode][]commandEntry{}

func init() {
	for mode, own := range map[sessionMode][]commandEntry{transitMode: transitCommands, readerMode: readerCommands} {
		entries := slices.Concat(sharedCommands, own)
		slices.SortFunc(entries, func(a, b commandEntry) int { return strings.Compare(a.name, b.name) })
		if len(slices.CompactFunc(slices.Clone(entries), func(a, b commandEntry) bool { return a.name == b.name })) != len(entries) {
			panic("nntp: a command is in a table twice")
		}
		commandSets[mode] = entries
	}
}

func commandTable(mode sessionMode) []commandEntry {
	return commandSets[mode]
}

// command dispatches one command line through the table of the session's
// mode.
func (s *nntpSession) command(command, args string) (bool, error) {
	entries := commandTable(s.mode)
	i, found := slices.BinarySearchFunc(entries, command, func(e commandEntry, name string) int { return strings.Compare(e.name, name) })
	// A refused TAKETHIS ends the session: its article follows, and could
	// not be told from commands.
	refuse := func(code int, text string) (bool, error) {
		return command == "TAKETHIS", s.reply(code, text)
	}
	if command == modeReaderCommand.name && strings.EqualFold(strings.Trim(args, " \t"), "READER") {
		return s.switchToReader(args)
	}
	switch {
	case found && entries[i].need == needFeed && s.legacy != "":
		if s.inbound == nil {
			// As a peer whose feed is paused gets it after its login.
			return true, s.reply(400, feedUnavailable)
		}
	case !s.encrypted && (!found || entries[i].need > needNothing):
		return refuse(483, "Encryption required")
	case !found && !s.authenticated() && slices.Contains(loginFirst[s.mode], command):
		return refuse(480, "Authentication required")
	case !found:
		return refuse(500, "Command unavailable")
	case entries[i].need >= needLogin && !s.authenticated():
		return refuse(480, "Authentication required")
	}
	return entries[i].run(s, command, args)
}

// reached is how far the session has come.
func (s *nntpSession) reached() need {
	switch {
	case !s.encrypted:
		return needNothing
	case !s.authenticated():
		return needTLS
	default:
		return needFeed
	}
}

// runs reports whether the session has what a command needs.
func (s *nntpSession) runs(need need) bool {
	return need <= s.reached() || need == needFeed && s.feedsByAddress()
}

// help answers HELP of RFC 3977 §7.2 with the usage of every command the
// session can run now.
func (s *nntpSession) help(_, args string) (bool, error) {
	if strings.Trim(args, " \t") != "" {
		return false, s.reply(501, "HELP takes no arguments")
	}
	if err := s.reply(100, "Help text follows"); err != nil {
		return true, err
	}
	output := bufio.NewWriter(s.conn)
	reached := s.reached()
	for _, entry := range commandTable(s.mode) {
		if entry.name == modeReaderCommand.name && s.offersModeReader() {
			if _, err := fmt.Fprintf(output, "  %s\r\n", modeReaderCommand.usage); err != nil {
				return true, err
			}
		}
		if entry.usage == "" || !s.runs(entry.need) || entry.need < reached && slices.Contains(stateSteps, entry.name) {
			continue
		}
		for line := range strings.SplitSeq(entry.usage, "\n") {
			if _, err := fmt.Fprintf(output, "  %s\r\n", line); err != nil {
				return true, err
			}
		}
	}
	return false, finishReaderBlock(output)
}

// offersModeReader reports whether MODE READER works now, rather than
// answering 502 and closing.
func (s *nntpSession) offersModeReader() bool {
	return s.mode == readerMode || !s.authenticated() && s.service.readerEnabled()
}

func (s *nntpSession) capabilitiesCommand(_, args string) (bool, error) {
	if keyword := strings.Trim(args, " \t"); keyword != "" && !validCapabilityKeyword(keyword) {
		return false, s.reply(501, "Invalid capability keyword")
	}
	return false, s.capabilities()
}

func (s *nntpSession) quit(_, args string) (bool, error) {
	if args != "" {
		return false, s.reply(501, "QUIT takes no arguments")
	}
	return true, s.reply(205, "Connection closing")
}

func (s *nntpSession) startTLS(_, args string) (bool, error) {
	if s.encrypted {
		return false, s.reply(502, "TLS is already active")
	}
	if args != "" {
		return false, s.reply(501, "STARTTLS takes no arguments")
	}
	// Any read-ahead bytes were sent before the TLS handshake. They must
	// never become commands on the authenticated stream.
	if s.reader.Buffered() != 0 {
		return true, s.reply(580, "Cannot initiate TLS")
	}
	if refusal := s.leaveLegacy(); refusal != "" {
		return true, s.reply(400, refusal)
	}
	if err := s.reply(382, "Continue with TLS negotiation"); err != nil {
		return true, err
	}
	if err := s.secure(); err != nil {
		return false, err
	}
	s.startedTLS = true
	return false, nil
}

func (s *nntpSession) authInfoCommand(_, args string) (bool, error) {
	return s.authInfo(args)
}

func (s *nntpSession) modeStream(_, args string) (bool, error) {
	variant, extra := nntpwire.SplitToken(args)
	if !strings.EqualFold("STREAM", variant) {
		return false, s.reply(500, "Command unavailable")
	}
	if strings.Trim(extra, " \t") != "" {
		return false, s.reply(501, "MODE STREAM takes no arguments")
	}
	return false, s.reply(203, "Streaming permitted")
}

func (s *nntpSession) ihaveCommand(_, args string) (bool, error) {
	if !s.service.flow.BeginInbound(s.inbound, true) {
		return true, s.reply(400, feedUnavailable)
	}
	defer s.service.flow.FinishInbound(s.inbound)
	return false, s.ihave(args)
}

func (s *nntpSession) check(_, args string) (bool, error) {
	return s.pipelineCheck(args)
}

func (s *nntpSession) takeThis(_, args string) (bool, error) {
	return s.pipelineTake(args)
}

// transitArticle answers HEAD and STAT by Message-ID in transit mode, as
// reader mode does, over every carried group. Transit has no selected
// group, so the number forms answer 412.
func (s *nntpSession) transitArticle(command, args string) (bool, error) {
	deadline := time.Now().Add(readerBrowseTimeout)
	ctx, cancel := context.WithDeadline(s.ctx, deadline)
	defer cancel()
	s.drainPipeline()
	if err := s.conn.SetWriteDeadline(deadline); err != nil {
		return true, err
	}
	return false, s.retrieveArticle(ctx, s.service.readers.FullView(), command, args)
}

func (s *nntpSession) modeReader(_, args string) (bool, error) {
	if !strings.EqualFold(strings.Trim(args, " \t"), "READER") {
		return false, s.reply(501, "Expected MODE READER")
	}
	if _, ok := s.readerView(); ok {
		return false, s.reply(200, "Reader mode, posting permitted")
	}
	return false, s.reply(201, "Reader mode, posting prohibited")
}

// readerLoginLost answers a reader whose login stopped being valid, and
// ends the session.
func (s *nntpSession) readerLoginLost() (bool, error) {
	return true, s.reply(480, "Authentication required")
}

func (s *nntpSession) post(_, args string) (bool, error) {
	if _, ok := s.readerView(); !ok {
		return s.readerLoginLost()
	}
	return false, s.readerPost(args)
}

// browseFunc is a reader command that reads the groups the reader may see.
type browseFunc func(s *nntpSession, ctx context.Context, view *reader.View, command, args string) error

// readerBrowse runs a browsing command under the reader's current view, with
// a deadline for the whole reply. A current group the reader may no longer
// see is dropped first.
func readerBrowse(run browseFunc) func(*nntpSession, string, string) (bool, error) {
	return func(s *nntpSession, command, args string) (bool, error) {
		view, ok := s.readerView()
		if !ok {
			return s.readerLoginLost()
		}
		if _, visible := view.Group(s.readerGroup); !visible {
			s.readerGroup, s.readerArticle = "", 0
		}
		deadline := time.Now().Add(readerBrowseTimeout)
		ctx, cancel := context.WithDeadline(s.ctx, deadline)
		defer cancel()
		if err := s.conn.SetWriteDeadline(deadline); err != nil {
			return true, err
		}
		return false, run(s, ctx, view, command, args)
	}
}
