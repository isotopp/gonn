package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"gonn/internal/admission"
	"gonn/internal/control"
	"gonn/internal/groups"
	"gonn/internal/site"
	"gonn/internal/sitefile"
	"gonn/internal/spamfilter"
	"gonn/internal/spamrules"
)

// bufferPlan says what buffer a command would make for a group that gonn has by
// itself (groups.IsOwn).
type bufferPlan struct {
	// BufferBytes is the size of the buffer, or 0 if none is to be made.
	BufferBytes int64 `json:"buffer_bytes"`
}

// roomForBuffer says whether a buffer of size bytes leaves gonn enough free
// space to take articles.
func (s *daemon) roomForBuffer(size int64) error {
	room, err := s.storageRoom()
	if err != nil {
		return fmt.Errorf("free space of the storage directory: %w", err)
	}
	if size > room {
		return fmt.Errorf("too little space for a buffer of %s: the disk has room for %s above disk.min-free (GONN_MIN_FREE)",
			sitefile.FormatCapacity(size), formatBytes(uint64(max(room, 0))))
	}
	return nil
}

// withOwnBuffer makes the buffer of an own group if there is none, and runs the
// request that needs it. It holds neither the mutex nor the readers' posts while
// the disk allocates the buffer. If the request fails, the new buffer goes again.
// made is the name of the new buffer, or empty.
func (s *daemon) withOwnBuffer(ctx context.Context, by, group string, size, defaultSize int64, request control.Request) (made, out string, err error) {
	made, err = s.storage.MakeOwnBuffer(ctx, group, size, defaultSize, s.roomForBuffer)
	if err != nil {
		return "", "", err
	}
	out, err = s.handle(ctx, by, request)
	if err != nil && made != "" {
		if undo := s.storage.UndoOwnBuffer(context.WithoutCancel(ctx), group, made); undo != nil {
			err = errors.Join(err, fmt.Errorf("the new buffer %s could not be removed: %w", made, undo))
		}
	}
	return made, out, err
}

// runSpamDrop sends a request that sets a check or a rule of the spam filter to
// drop. If the group spam has no buffer for the copies of dropped articles, it
// says how much space that takes and asks, unless yes is set. The daemon makes
// the buffer and carries out the request, or does neither.
func runSpamDrop(cmd *cobra.Command, siteDir string, yes bool, request control.Request) error {
	if !yes {
		err := confirm(cmd, false, func() (string, error) {
			plan, err := structuredReply[spamDropPlan](cmd, siteDir, control.Request{Action: "spam.drop.plan"})
			return spamBufferQuestion(plan.BufferBytes), err
		})
		if err != nil {
			return err
		}
	}
	return runControlCommand(cmd, siteDir, control.Request{Action: "spam.drop", Args: append([]string{request.Action}, request.Args...)})
}

// carriesSpam reports whether the site carries an ordinary group called spam. It
// keeps that, and has no copies of dropped articles.
func (s *daemon) carriesSpam() bool {
	_, carried := s.admission.State().Groups.Lookup(groups.Spam)
	return carried
}

// spamDropPlan says what spamDrop would do besides its request.
type spamDropPlan struct {
	bufferPlan
	// Question is what to ask before the buffer is made, without its question mark. It
	// is empty if none is to be made.
	Question string `json:"question"`
	// NoCopies is set if the site carries a group called spam, so that no copies are
	// kept.
	NoCopies bool `json:"no_copies"`
}

func newSpamDropPlan(bytes int64) spamDropPlan {
	return spamDropPlan{bufferPlan: bufferPlan{BufferBytes: bytes}, Question: spamBufferQuestion(bytes)}
}

// spamBufferQuestion is what the command and the web ask before a buffer of this size
// is made, or "" for none. The command makes it from the size and does not take it from
// the answer: a gonn from before Question would have none, and the buffer would be made
// without a yes.
func spamBufferQuestion(bytes int64) string {
	if bytes == 0 {
		return ""
	}
	return "Make a buffer of " + sitefile.FormatCapacity(bytes) + " on the disk for copies of dropped articles"
}

// planSpamDrop says what buffer spamDrop would make, or why it would refuse.
func (s *daemon) planSpamDrop(args []string) (spamDropPlan, error) {
	if len(args) != 0 {
		return spamDropPlan{}, errors.New("plan takes no arguments")
	}
	if s.carriesSpam() {
		return spamDropPlan{NoCopies: true}, nil
	}
	bytes, err := s.storage.CheckOwnBuffer(groups.Spam, 0, site.SpamBufferBytes, s.roomForBuffer)
	return newSpamDropPlan(bytes), err
}

// spamDrop carries out the action in args, which sets something to drop, and
// first makes the buffer of the group spam if there is none.
func (s *daemon) spamDrop(ctx context.Context, by string, args []string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("expected an action and its arguments")
	}
	request := control.Request{Action: args[0], Args: args[1:]}
	if !setsToDrop(request) {
		return "", fmt.Errorf("%s does not set a check or a rule of the spam filter", request.Action)
	}
	if s.carriesSpam() {
		out, err := s.handle(ctx, by, request)
		if err != nil {
			return "", err
		}
		return out + "the site carries a group called spam, so gonn keeps no copies of dropped articles\n", nil
	}
	made, out, err := s.withOwnBuffer(ctx, by, groups.Spam, 0, site.SpamBufferBytes, request)
	if err != nil {
		return "", err
	}
	if made != "" {
		out = fmt.Sprintf("made buffer %s of %s\n", made, sitefile.FormatCapacity(site.SpamBufferBytes)) + out
	}
	return out, nil
}

// setsToDrop reports whether a request is one that spamDrop carries out. Any other
// would get past what is decided by the name of an action.
func setsToDrop(request control.Request) bool {
	switch request.Action {
	case "config.set":
		return len(request.Args) == 2 && strings.HasPrefix(request.Args[0], "spam.")
	case "spam.rule.add", "spam.rule.set":
		return true
	}
	return false
}

// noSpamCopies says why gonn has no place for copies of dropped articles, or nil
// if it has one or the site carries a group called spam.
func (s *daemon) noSpamCopies() error {
	if s.carriesSpam() {
		return nil
	}
	state := s.admission.State()
	return admission.NoRoomFor(groups.Spam, state.Groups, state.Storage)
}

// warnNoSpamCopies requires the daemon's mutex, or runs before the daemon serves. If a
// check or a rule drops articles and there is no place for the copies, it logs that,
// and returns a line for the operator. An edit by hand can lead to that, since only
// the commands make the buffer.
func (s *daemon) warnNoSpamCopies() string {
	command := s.dropCommand()
	if command == "" {
		return ""
	}
	err := s.noSpamCopies()
	if err == nil {
		return ""
	}
	slog.Warn("the spam filter drops articles without keeping copies in the group spam", "reason", err, "command", command)
	return fmt.Sprintf("warning: gonn keeps no copies of dropped articles: %v; use %s, which makes the buffer\n", err, command)
}

// dropCommand requires the daemon's mutex, or runs before the daemon serves. It
// returns the command that sets to drop what drops articles already, or nothing if
// nothing does. If there is more than one, each makes the buffer.
func (s *daemon) dropCommand() string {
	for _, check := range s.cfg.Spam.Checks() {
		if check.Mode == spamfilter.Drop {
			return "gonn spam mode " + string(check.Check) + " drop"
		}
	}
	now := time.Now()
	for i := range s.spamRules.Len() {
		if rule := s.spamRules.At(i); rule.Action == spamrules.Drop && !s.spamRules.Over(i, now) {
			return "gonn spam rule set " + rule.Name + " --action drop"
		}
	}
	return ""
}

// checkDropSetting refuses to set a check to drop with config set while there is
// no place for the copies. spam has the new value.
func (s *daemon) checkDropSetting(key string, spam spamfilter.Settings) error {
	for _, check := range spam.Checks() {
		if key != "spam."+string(check.Check) || check.Mode != spamfilter.Drop {
			continue
		}
		if err := s.noSpamCopies(); err != nil {
			return fmt.Errorf("%s cannot be set to drop: %w; use gonn spam mode %s drop, which makes the buffer", key, err, check.Check)
		}
	}
	return nil
}
