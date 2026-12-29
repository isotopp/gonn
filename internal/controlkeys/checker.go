package controlkeys

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"gonn/internal/checkgroups"
	"gonn/internal/pgpcontrol"
)

var errSwitchedOff = errors.New("the check of signatures is switched off")

// Checker checks control messages with the program and the keys of a site. It
// may be used from many goroutines. After a change of the keys or of the
// program, make a new one.
type Checker struct {
	// Program is the GnuPG 1.4 to use. With an empty path, checking is off.
	Program pgpcontrol.Program
	// Site is the site directory, whose keyring the program reads.
	Site string
	Keys Set
}

// Names are the groups that a control message is about.
type Names struct {
	// Groups has the group of a newgroup or rmgroup, or all that a checkgroups
	// lists.
	Groups []string
	// Scope is that of a checkgroups, which also removes groups that it does
	// not list. It is the zero Scope for the others.
	Scope checkgroups.Scope
}

// Verdict is what a check of a control message found.
type Verdict struct {
	// Result says who signed the message. A good signature with a key that the
	// site does not have settings for has the outcome UnknownKey.
	pgpcontrol.Result
	// Key is the site's key that signed the message. Only a good signature
	// has one.
	Key Key
	// Covers reports whether the pattern of the key selects all the names of
	// the message.
	Covers bool
}

// Genuine reports whether the message may take effect: the signature is good,
// and the key is on and is for all the names.
func (v Verdict) Genuine() bool {
	return v.Outcome == pgpcontrol.Good && v.Key.Enabled && v.Covers
}

// Ready runs the program and returns its version, or an error that says why no
// message can be found genuine: checking is off, no key is on, or the program
// is missing or no GnuPG 1.4.
func (c Checker) Ready(ctx context.Context) (version string, err error) {
	if c.Program.Path == "" {
		return "", errSwitchedOff
	}
	on := false
	for _, key := range c.Keys.keys {
		on = on || key.Enabled
	}
	if !on {
		return "", errors.New("no key is switched on")
	}
	return c.Program.Version(ctx)
}

// Check checks the signature of an article, as pgpcontrol.Program.Check does,
// and compares its key with the names that the article is about. The caller
// takes the names from the same article.
func (c Checker) Check(ctx context.Context, article []byte, names Names) Verdict {
	return c.Keys.judge(c.Program.Check(ctx, filepath.Join(c.Site, KeyringFile), article), names)
}

// Again judges the names once more by the keys that c has, for a message that
// an earlier Checker found to have a good signature. The keys may have changed
// since. It does not run the program. Any other verdict stays as it is.
func (c Checker) Again(verdict Verdict, names Names) Verdict {
	if verdict.Outcome != pgpcontrol.Good {
		return verdict
	}
	if c.Program.Path == "" {
		return Verdict{Result: pgpcontrol.Result{Reason: errSwitchedOff.Error()}}
	}
	result := verdict.Result
	result.Reason = ""
	return c.Keys.judge(result, names)
}

// CanCover reports whether a message about names can be genuine at all: a key
// that is on is good for all of them. It does not run the program.
func (c Checker) CanCover(names Names) bool {
	if c.Program.Path == "" {
		return false
	}
	for _, key := range c.Keys.keys {
		if key.Enabled && key.covers(names) {
			return true
		}
	}
	return false
}

// judge compares the key of a result with names.
func (s Set) judge(result pgpcontrol.Result, names Names) Verdict {
	if result.Outcome != pgpcontrol.Good {
		return Verdict{Result: result}
	}
	key, ok := s.keys[result.Fingerprint]
	if !ok {
		return Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.UnknownKey,
			Reason: fmt.Sprintf("key %s has no settings", result.Fingerprint)}}
	}
	verdict := Verdict{Result: result, Key: key, Covers: key.covers(names)}
	switch {
	case !key.Enabled:
		verdict.Reason = fmt.Sprintf("key %s is switched off", key.Fingerprint)
	case !verdict.Covers:
		verdict.Reason = fmt.Sprintf("key %s is only for %s", key.Fingerprint, key.Pattern)
	}
	return verdict
}

// covers reports whether the pattern of the key selects all names, and there
// is at least one.
func (k Key) covers(names Names) bool {
	for _, name := range names.Groups {
		if !k.policy.Match(name) {
			return false
		}
	}
	if len(names.Scope.Hierarchies()) > 0 {
		return names.Scope.SelectedBy(k.policy)
	}
	return len(names.Groups) > 0
}
