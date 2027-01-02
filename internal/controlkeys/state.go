package controlkeys

import (
	"strings"

	"github.com/isotopp/gonn/internal/pgpcontrol"
)

// State is what a check says about a control message, in the words of the
// review list. The zero State is that of a message that was not checked.
type State string

// The states of a message that was checked.
const (
	// GoodSignature is the state of a genuine message (Verdict.Genuine).
	GoodSignature State = "good signature"
	// KeySwitchedOff and WrongHierarchy are those of a message with a good
	// signature that does not count: its key is off, or is not for all the
	// names of the message.
	KeySwitchedOff State = "key switched off"
	WrongHierarchy State = "wrong hierarchy"
	// The others are the outcomes of pgpcontrol.
	UnknownKey      State = "unknown key"
	CannotBeChecked State = "cannot be checked"
	Unsigned        State = "unsigned"
	BadSignature    State = "bad signature"
)

// States lists the states of checked messages in the order they are reported.
var States = [...]State{GoodSignature, KeySwitchedOff, WrongHierarchy, UnknownKey, CannotBeChecked, Unsigned, BadSignature}

// String returns the words of the review list.
func (s State) String() string {
	if s == "" {
		return "not checked"
	}
	return string(s)
}

// Label returns the state as a word for metrics and field names, such as
// good_signature.
func (s State) Label() string {
	return strings.ReplaceAll(s.String(), " ", "_")
}

// Rank returns how much a state is worth when two messages compete for one
// place in the review list. Only the owner of one of the site's keys gets a
// good signature, so these come first. Anyone can make a message with an
// unknown key, or with a signature that cannot be checked. Yet such a message
// may be genuine, so one without a signature ranks below it.
func (s State) Rank() int {
	switch s {
	case GoodSignature:
		return 3
	case KeySwitchedOff, WrongHierarchy:
		return 2
	case UnknownKey, CannotBeChecked:
		return 1
	default:
		return 0
	}
}

// State returns the state of the message.
func (v Verdict) State() State {
	switch v.Outcome {
	case pgpcontrol.Good:
		switch {
		case !v.Key.Enabled:
			return KeySwitchedOff
		case !v.Covers:
			return WrongHierarchy
		}
		return GoodSignature
	case pgpcontrol.UnknownKey:
		return UnknownKey
	case pgpcontrol.Unsigned:
		return Unsigned
	case pgpcontrol.Bad:
		return BadSignature
	default:
		return CannotBeChecked
	}
}
