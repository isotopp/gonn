package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/sitefile"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamrules"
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
// made is the name of the new buffer, or empty. may says whether a buffer of a size may
// be made, such as roomForBuffer.
func (s *daemon) withOwnBuffer(ctx context.Context, by, group string, size, defaultSize int64, may func(int64) error, request control.Request) (made, out string, err error) {
	made, err = s.storage.MakeOwnBuffer(ctx, group, size, defaultSize, may)
	if err != nil {
		return "", "", err
	}
	out, err = s.handle(ctx, by, request)
	if errors.Is(err, sitefile.ErrNotSynced) {
		// The file of the request is saved and may need the buffer, so that has to stay.
		return "", "", refuseFor("the change is saved and has its buffer, but the disk did not confirm that; run gonn reload to use it", err)
	}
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
// the buffer and carries out the request, or does neither. It gets what was agreed to,
// so it makes no buffer that nobody was asked about.
func runSpamDrop(cmd *cobra.Command, siteDir string, yes bool, request control.Request) error {
	agreed := anyBuffer // Without a terminal nobody can be asked, as with every command.
	if !yes {
		err := confirm(cmd, false, func() (string, error) {
			plan, err := structuredReply[spamDropPlan](cmd, siteDir, control.Request{Action: "spam.drop.plan"})
			agreed = strconv.FormatInt(plan.BufferBytes, 10)
			return spamBufferQuestion(plan.BufferBytes), err
		})
		if err != nil {
			return err
		}
	}
	return runControlCommand(cmd, siteDir, control.Request{Action: "spam.drop", Args: append([]string{agreed, request.Action}, request.Args...)})
}

// anyBuffer is what a request says instead of a size if a buffer of any size may be made.
const anyBuffer = "any"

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
// first makes the buffer of the group spam if there is none. Before the action, args have
// what was agreed to: the size of that buffer in bytes, 0 for none, or anyBuffer. If the
// buffer to make has another size, spamDrop refuses with the question. So it does with
// the command of v0.8.0, which does not say what it asked.
func (s *daemon) spamDrop(ctx context.Context, by string, args []string) (string, error) {
	agreed, request := control.Carried(args)
	var bytes int64
	if agreed != "" && agreed != anyBuffer {
		var err error
		if bytes, err = strconv.ParseInt(agreed, 10, 64); err != nil || bytes < 0 {
			return "", fmt.Errorf("expected the size of the buffer in bytes, or %s, and not %q", anyBuffer, agreed)
		}
	}
	if request.Action == "" {
		return "", errors.New("expected an action and its arguments")
	}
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
	// Storage asks this under its lock, right before it makes the buffer.
	may := func(size int64) error {
		if err := s.roomForBuffer(size); err != nil {
			return err
		}
		if agreed != anyBuffer && bytes != size {
			return fmt.Errorf("nothing was changed, since this has to be asked first: %s?", spamBufferQuestion(size))
		}
		return nil
	}
	made, out, err := s.withOwnBuffer(ctx, by, groups.Spam, 0, site.SpamBufferBytes, may, request)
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

// uncopiedDrop says that gonn drops articles and has no place for the copies. An edit by
// hand can lead to that, since only the commands and the web make the buffer.
type uncopiedDrop struct {
	// Check or Rule is what drops, and the other is empty. If more than one does, this is
	// one of them: to set it to drop once more makes the buffer for all.
	Check spamfilter.Check `json:"check"`
	Rule  string           `json:"rule"`
	// Reason is why there is no place.
	Reason string `json:"reason"`
}

func (d uncopiedDrop) command() string {
	if d.Rule != "" {
		return "gonn spam rule set " + d.Rule + " --action drop"
	}
	return "gonn spam mode " + string(d.Check) + " drop"
}

func (d uncopiedDrop) warning() string {
	return fmt.Sprintf("warning: gonn keeps no copies of dropped articles: %s; use %s, which makes the buffer\n", d.Reason, d.command())
}

// dropsWithoutCopies requires the daemon's mutex, or runs before the daemon serves. It
// returns nil if nothing drops articles, if there is a place for the copies, or if the
// site carries a group called spam.
func (s *daemon) dropsWithoutCopies() *uncopiedDrop {
	drop := s.dropper()
	if drop == nil {
		return nil
	}
	err := s.noSpamCopies()
	if err == nil {
		return nil
	}
	drop.Reason = err.Error()
	return drop
}

// dropper returns the first check or rule that drops articles, or nil.
func (s *daemon) dropper() *uncopiedDrop {
	for _, check := range s.cfg.Spam.Checks() {
		if check.Mode == spamfilter.Drop {
			return &uncopiedDrop{Check: check.Check}
		}
	}
	now := time.Now()
	rules := s.spamRules.Rules()
	for i := range rules.Len() {
		if rule := rules.At(i); rule.Action == spamrules.Drop && !rules.Over(i, now) {
			return &uncopiedDrop{Rule: rule.Name}
		}
	}
	return nil
}

// warnNoSpamCopies requires the daemon's mutex, or runs before the daemon serves. If
// gonn dropsWithoutCopies, it logs that and returns a line for the operator.
func (s *daemon) warnNoSpamCopies() string {
	drop := s.dropsWithoutCopies()
	if drop == nil {
		return ""
	}
	slog.Warn("the spam filter drops articles without keeping copies in the group spam", "reason", drop.Reason, "command", drop.command())
	return drop.warning()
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
