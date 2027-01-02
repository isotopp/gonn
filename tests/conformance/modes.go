//go:build conformance

package conformance

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The mode checks of US-05: CAPABILITIES before and after MODE READER,
// MODE READER before and after STARTTLS, and MODE READER after a peer
// login, at both sites. gonn's answers must be those of US-02 and US-03
// (docs/reference/nntp-responses.md, "Modes"); INN's are compared with
// them.

// modeLabels are the capabilities that tell a session's mode and state
// (RFC 3977 section 3.4.2, RFC 4642 section 2.2.2, RFC 4643 section 2.2).
var modeLabels = []string{"AUTHINFO", "IHAVE", "MODE-READER", "READER", "STARTTLS", "STREAMING"}

// closeWait is how long the server has to close a connection after a 502
// to MODE READER (RFC 3977 section 5.3.2).
const closeWait = 5 * time.Second

// modeReply is a site's reply to one step of a mode sequence.
type modeReply struct {
	code   int
	labels []string // of a CAPABILITIES reply: those of modeLabels, sorted
	close  bool     // a step that waits for the server to close
	closed bool     // whether it did
	err    error
}

func (r modeReply) String() string {
	switch {
	case r.err != nil:
		return "no reply: " + r.err.Error()
	case r.close && r.closed:
		return "closed"
	case r.close:
		return "open"
	case r.code == 101 && len(r.labels) == 0:
		return "101 (none of " + strings.Join(modeLabels, " ") + ")"
	case r.code == 101:
		return "101 " + strings.Join(r.labels, " ")
	}
	return strconv.Itoa(r.code)
}

// modeLabelsOf returns the labels of modeLabels among a capability list's
// lines, sorted and without repeats.
func modeLabelsOf(lines []string) []string {
	var labels []string
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		label := strings.ToUpper(fields[0])
		if slices.Contains(modeLabels, label) && !slices.Contains(labels, label) {
			labels = append(labels, label)
		}
	}
	slices.Sort(labels)
	return labels
}

// modeWant is the reply gonn must give to a step.
type modeWant struct {
	codes     []int    // one of these codes
	has, lack []string // for CAPABILITIES: labels listed, and not listed
	closed    bool     // for a step that waits: the server closed
}

func (w modeWant) met(r modeReply) bool {
	if r.err != nil {
		return false
	}
	if r.close {
		return r.closed == w.closed
	}
	if !slices.Contains(w.codes, r.code) {
		return false
	}
	for _, label := range w.has {
		if !slices.Contains(r.labels, label) {
			return false
		}
	}
	for _, label := range w.lack {
		if slices.Contains(r.labels, label) {
			return false
		}
	}
	return true
}

func (w modeWant) String() string {
	if w.codes == nil {
		if w.closed {
			return "closed"
		}
		return "open"
	}
	codes := make([]string, len(w.codes))
	for i, code := range w.codes {
		codes[i] = strconv.Itoa(code)
	}
	parts := []string{strings.Join(codes, " or ")}
	if len(w.has) > 0 {
		parts = append(parts, "with "+strings.Join(w.has, " "))
	}
	if len(w.lack) > 0 {
		parts = append(parts, "without "+strings.Join(w.lack, " "))
	}
	return strings.Join(parts, ", ")
}

// modeSite is one site's listener for a mode sequence, and its accounts.
type modeSite struct {
	name           string
	connect        func() (*Client, error)
	tls            *tls.Config
	readerPassword string
	peerUser       string
	peerPassword   string
}

// modeStep is one step of a sequence: what the harness does, and what
// gonn must answer.
type modeStep struct {
	name, source string
	gonn         modeWant
	run          func(*Client, modeSite) modeReply
}

// modeSequence is one session per site, with its steps in order.
type modeSequence struct {
	name      string
	transport string // "STARTTLS" or "implicit TLS": which listener of each site
	steps     []modeStep
}

// modeRow compares the two sites' replies to a step: FAIL when gonn's
// reply is not its own (US-02, US-03), else same or DIFF.
func modeRow(step modeStep, inn, gonn modeReply) (result, detail string) {
	detail = fmt.Sprintf("INN %s; gonn %s; gonn wants %s (%s)", inn, gonn, step.gonn, step.source)
	switch {
	case !step.gonn.met(gonn):
		return resultFail, detail
	case inn.String() != gonn.String():
		return resultDiff, detail
	}
	return resultSame, detail
}

// runModeSequence runs the steps on one session of the site. A step after
// one that ended the session reports the error the client gets.
func runModeSequence(site modeSite, steps []modeStep) []modeReply {
	replies := make([]modeReply, len(steps))
	client, err := site.connect()
	if err != nil {
		for i := range replies {
			replies[i] = modeReply{err: err}
		}
		return replies
	}
	defer client.Close()
	for i, step := range steps {
		replies[i] = step.run(client, site)
	}
	return replies
}

// The steps of the sequences.

func modeCapabilities(client *Client, _ modeSite) modeReply {
	response, err := client.Command("CAPABILITIES")
	if err != nil {
		return modeReply{err: err}
	}
	reply := modeReply{code: response.Code}
	if response.Code == 101 {
		lines, err := client.ReadLines()
		if err != nil {
			return modeReply{err: err}
		}
		reply.labels = modeLabelsOf(lines)
	}
	return reply
}

func modeCommand(line string) func(*Client, modeSite) modeReply {
	return func(client *Client, _ modeSite) modeReply {
		response, err := client.Command(line)
		return modeReply{code: response.Code, err: err}
	}
}

func modeStartTLS(client *Client, site modeSite) modeReply {
	response, err := client.StartTLS(site.tls)
	return modeReply{code: response.Code, err: err}
}

func modeLogin(user func(modeSite) (string, string)) func(*Client, modeSite) modeReply {
	return func(client *Client, site modeSite) modeReply {
		name, password := user(site)
		response, err := client.Command("AUTHINFO USER " + name)
		if err == nil && response.Code == 381 {
			response, err = client.Command("AUTHINFO PASS " + password)
		}
		return modeReply{code: response.Code, err: err}
	}
}

func readerAccount(site modeSite) (string, string) { return compareUser, site.readerPassword }
func peerAccount(site modeSite) (string, string)   { return site.peerUser, site.peerPassword }

func modeClosed(client *Client, _ modeSite) modeReply {
	return modeReply{close: true, closed: client.ClosedByServer(closeWait)}
}

// Steps that more than one sequence has.
var (
	readerLoginStep = modeStep{"reader login", "RFC 4643 section 2.3", modeWant{codes: []int{281}}, modeLogin(readerAccount)}
	readerGroupStep = modeStep{"GROUP after the reader login", "RFC 3977 section 6.1.1", modeWant{codes: []int{211}}, modeCommand("GROUP " + sharedGroup)}
)

// modeSequences are the sessions of TestModes.
var modeSequences = []modeSequence{
	{"MODE READER before STARTTLS", "STARTTLS", []modeStep{
		{"CAPABILITIES before MODE READER, no TLS", "US-02, RFC 3977 section 3.4.2",
			modeWant{codes: []int{101}, has: []string{"MODE-READER", "STARTTLS"}, lack: []string{"AUTHINFO", "IHAVE", "READER", "STREAMING"}}, modeCapabilities},
		{"MODE READER, no TLS", "US-03, RFC 3977 section 5.3.2",
			modeWant{codes: []int{201}}, modeCommand("MODE READER")},
		{"CAPABILITIES after MODE READER, no TLS", "US-03, RFC 3977 section 3.4.2",
			modeWant{codes: []int{101}, has: []string{"READER", "STARTTLS"}, lack: []string{"IHAVE", "MODE-READER", "STREAMING"}}, modeCapabilities},
		{"STARTTLS after MODE READER", "US-03, RFC 4642 section 2.2.2",
			modeWant{codes: []int{382}}, modeStartTLS},
		{"CAPABILITIES after MODE READER and STARTTLS", "US-03, RFC 4642 section 2.2.2",
			modeWant{codes: []int{101}, has: []string{"AUTHINFO", "READER"}, lack: []string{"IHAVE", "MODE-READER", "STARTTLS", "STREAMING"}}, modeCapabilities},
		readerLoginStep,
		readerGroupStep,
	}},
	{"MODE READER after STARTTLS", "STARTTLS", []modeStep{
		{"STARTTLS before MODE READER", "US-02, RFC 4642 section 2.2",
			modeWant{codes: []int{382}}, modeStartTLS},
		{"CAPABILITIES after STARTTLS, before MODE READER", "RFC 3977 section 3.4.2, against RFC 4642 section 2.2.2",
			modeWant{codes: []int{101}, has: []string{"AUTHINFO", "MODE-READER"}, lack: []string{"READER", "STARTTLS"}}, modeCapabilities},
		{"MODE READER after STARTTLS", "US-03: accepted, though RFC 4642 section 2.2.2 says a client must not send it",
			modeWant{codes: []int{201}}, modeCommand("MODE READER")},
		{"CAPABILITIES after STARTTLS and MODE READER", "US-03, RFC 3977 section 3.4.2",
			modeWant{codes: []int{101}, has: []string{"AUTHINFO", "READER"}, lack: []string{"IHAVE", "MODE-READER", "STARTTLS", "STREAMING"}}, modeCapabilities},
		readerLoginStep,
		readerGroupStep,
	}},
	{"MODE READER on implicit TLS", "implicit TLS", []modeStep{
		{"CAPABILITIES before MODE READER, implicit TLS", "US-02, RFC 3977 section 3.4.2",
			modeWant{codes: []int{101}, has: []string{"AUTHINFO", "MODE-READER"}, lack: []string{"IHAVE", "READER", "STARTTLS", "STREAMING"}}, modeCapabilities},
		{"MODE READER, implicit TLS", "US-03, RFC 3977 section 5.3.2",
			modeWant{codes: []int{201}}, modeCommand("MODE READER")},
		{"CAPABILITIES after MODE READER, implicit TLS", "US-03, RFC 3977 section 3.4.2",
			modeWant{codes: []int{101}, has: []string{"AUTHINFO", "READER"}, lack: []string{"IHAVE", "MODE-READER", "STARTTLS", "STREAMING"}}, modeCapabilities},
		readerLoginStep,
		readerGroupStep,
	}},
	{"MODE READER after a peer login", "implicit TLS", []modeStep{
		{"peer login", "RFC 4643 section 2.3",
			modeWant{codes: []int{281}}, modeLogin(peerAccount)},
		{"CAPABILITIES after a peer login", "US-02, RFC 4643 section 2.2",
			modeWant{codes: []int{101}, has: []string{"IHAVE", "STREAMING"}, lack: []string{"AUTHINFO", "MODE-READER", "READER"}}, modeCapabilities},
		{"MODE READER after a peer login", "US-03, RFC 4643 section 2.2",
			modeWant{codes: []int{502}}, modeCommand("MODE READER")},
		{"connection after the 502", "US-03, RFC 3977 section 5.3.2",
			modeWant{closed: true}, modeClosed},
	}},
}

// modeSites returns INN's and gonn's listener for a transport. INN has no
// implicit TLS for readers: its implicit TLS is the stunnel in front of
// innd, from an address innd takes for its peer gonn-conformance.
func modeSites(setup *Setup, transport string) [2]modeSite {
	inn := modeSite{name: "INN", tls: setup.INNTLS, readerPassword: setup.CompareINNPassword, peerUser: innPeerUser, peerPassword: setup.GonnToINNPassword}
	gonn := modeSite{name: "gonn", tls: setup.GonnTLS, readerPassword: setup.CompareGonnPassword, peerUser: harnessUser, peerPassword: setup.HarnessPassword}
	if transport == "STARTTLS" {
		inn.connect = func() (*Client, error) { return DialPlain(innReaderAddress, ioTimeout) }
		gonn.connect = func() (*Client, error) { return DialPlain(gonnSTARTTLSAddress, ioTimeout) }
	} else {
		inn.connect = func() (*Client, error) { return DialTLS(innTransitAddress, setup.INNTLS, ioTimeout) }
		gonn.connect = func() (*Client, error) { return DialTLS(gonnImplicitTLSAddress, setup.GonnTLS, ioTimeout) }
	}
	return [2]modeSite{inn, gonn}
}

// ClosedByServer reports whether the server closes the connection within
// the time given, without sending anything more.
func (c *Client) ClosedByServer(within time.Duration) bool {
	c.conn.SetDeadline(time.Now().Add(within))
	_, err := c.reader.ReadByte()
	var timeout net.Error
	return err != nil && !(errors.As(err, &timeout) && timeout.Timeout())
}
