package submission

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"os"
	"regexp"
	"strings"
)

// Step is a part of a submission. Its value is one word, such as tls, for
// log lines and metric labels.
type Step string

// The steps in their order.
const (
	// StepPrepare covers what is checked before connecting: mail is set
	// up, the addresses are valid, and the text can be sent unchanged.
	StepPrepare Step = "prepare"
	// StepWait is the wait for one of the places.
	StepWait Step = "wait"
	// StepConnect is the connection, the greeting and the first EHLO.
	StepConnect Step = "connect"
	// StepTLS is STARTTLS with the check of the certificate, and the EHLO
	// after it.
	StepTLS       Step = "tls"
	StepLogin     Step = "login"
	StepSender    Step = "sender"
	StepRecipient Step = "recipient"
	// StepMessage is the text and the server's answer to it.
	StepMessage Step = "message"
)

// Steps lists the steps in their order.
var Steps = [...]Step{StepPrepare, StepWait, StepConnect, StepTLS, StepLogin, StepSender, StepRecipient, StepMessage}

// describe says the step in an error message.
func (s Step) describe() string {
	switch s {
	case StepPrepare:
		return "prepare the mail"
	case StepWait:
		return "wait for a free place to submit"
	case StepConnect:
		return "connect to the mail server"
	case StepTLS:
		return "start TLS with the mail server"
	case StepLogin:
		return "log in to the mail server"
	case StepSender:
		return "name the sender to the mail server"
	case StepRecipient:
		return "name the recipient to the mail server"
	}
	return "hand the message to the mail server"
}

var (
	// ErrOff is the cause of an Error when the settings name no server.
	ErrOff = errors.New("mail is off")
	// ErrEightBit is the cause of an Error when the message has 8-bit
	// bytes the server does not offer to take.
	ErrEightBit = errors.New("the message has 8-bit text that the mail server does not take")
)

// Error says which step of a submission failed. It wraps ErrOff,
// ErrEightBit, context.DeadlineExceeded (out of time) or context.Canceled
// where one of them is the cause, and nothing else, so no raw text from the
// server can get out through it.
type Error struct {
	Step Step
	// Code is the server's reply code, 0 if the failure is not a reply.
	Code int
	// Reason is one short line of printable ASCII without the password,
	// fit for a log line and an NNTP reply. It may name the mail server
	// and quote its reply.
	Reason string
	// MaybeSent reports that the whole message went out but no answer to
	// it came back, so the server may have taken it.
	MaybeSent bool

	cause error
}

func (e *Error) Error() string {
	text := e.Step.describe() + ": " + e.Reason
	if e.MaybeSent {
		text += "; the server may have taken the message"
	}
	return text
}

func (e *Error) Unwrap() error { return e.cause }

// failAfterText makes the error for a failure after the whole text went
// out. Only a refusal says that the server did not take the message.
func (c *connection) failAfterText(err error) error {
	failed := c.fail(StepMessage, err)
	failed.MaybeSent = failed.Code < 400
	return failed
}

// fail makes the error for a failure at step. A reply the server gave
// counts even if the time ran out meanwhile.
func (c *connection) fail(step Step, err error) *Error {
	failed := &Error{Step: step}
	var reply *textproto.Error
	var garbled textproto.ProtocolError
	switch {
	case errors.As(err, &reply):
		failed.Code = reply.Code
		text := reply.Msg
		if step == StepLogin {
			// A server may repeat the password here, in any form.
			text = statusCode.FindString(text)
		}
		failed.Reason = strings.TrimSpace(fmt.Sprintf("the server replied %03d %s", reply.Code, c.clean(text)))
	case c.ctx.Err() != nil && errors.Is(c.ctx.Err(), context.Canceled):
		failed.Reason, failed.cause = "cancelled", context.Canceled
	case c.ctx.Err() != nil, errors.Is(err, os.ErrDeadlineExceeded):
		failed.Reason, failed.cause = "out of time", context.DeadlineExceeded
	case errors.Is(err, ErrEightBit):
		failed.Reason, failed.cause = ErrEightBit.Error(), ErrEightBit
	case errors.As(err, &garbled):
		failed.Reason = "the server sent a line that is not an SMTP reply"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		failed.Reason = "the server closed the connection"
	default:
		failed.Reason = c.clean(err.Error())
	}
	return failed
}

// statusCode matches an enhanced status code (RFC 3463) at the start of a
// reply's text.
var statusCode = regexp.MustCompile(`^[245]\.[0-9]{1,3}\.[0-9]{1,3}\b`)

// maxReason is the most of a server's text an error shows, so that an NNTP
// reply with it stays below 512 bytes (RFC 3977 section 3.1).
const maxReason = 200

// clean makes text, which may come from the server, one short line of
// printable ASCII. It drops a text that holds the password, plain or as it
// was sent.
func (c *connection) clean(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	secret := string(c.settings.Password)
	for _, form := range []string{strings.Join(strings.Fields(secret), " "), base64.StdEncoding.EncodeToString([]byte(secret)), c.settings.plainResponse()} {
		if form = strings.TrimRight(form, "="); form != "" && strings.Contains(text, form) {
			return "(text left out, it repeats the password)"
		}
	}
	text = strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' {
			return '?'
		}
		return r
	}, text)
	if len(text) > maxReason {
		text = text[:maxReason] + "..."
	}
	return text
}
