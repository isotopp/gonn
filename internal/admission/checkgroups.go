package admission

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/checkgroups"
	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/logtext"
	"github.com/isotopp/gonn/internal/metadata"
)

// isCheckgroups reports whether the article's one Control header is a
// checkgroups.
func isCheckgroups(parsed article.Parsed) bool {
	return controlCommand(parsed) == "checkgroups"
}

// readCheckgroups reads a checkgroups as an entry for the review list, with the
// names that a key must be good for. Its body is
// the application/news-checkgroups entity, the whole body or inside
// multipart/mixed, or the whole body without MIME structure (RFC 5537
// §5.2.3). One that is not valid, has no scope, whose body exceeds the limits,
// or whose multipart/mixed body holds no such entity is not read. Dropped
// descriptions are written to log, and so is a checkgroups that cannot be read,
// except one over the limits.
//
// It is pending for its scope, in place of a pending checkgroups for the same scope that is older: a
// lower serial when both have one, otherwise an earlier Date; one without
// a serial never replaces one with a serial (RFC 5537 §5.2.3). One older
// than the last checkgroups applied for the scope is not listed
// (olderThanApplied).
func (a *Service) readCheckgroups(log *slog.Logger, parsed article.Parsed, raw []byte) (metadata.PendingControl, controlkeys.Names, bool) {
	none := metadata.PendingControl{}
	if !article.ValidMessageID(parsed.MessageID) {
		return none, controlkeys.Names{}, false
	}
	whole := articleBody(raw)
	if signed(parsed) { // The signature does not cover them.
		whole = trimLineEnds(whole)
	}
	body, found, err := article.Entity(parsed.Headers, whole, checkgroupsType)
	if err != nil {
		logUnreadCheckgroups(log, parsed.MessageID, err)
		return none, controlkeys.Names{}, false
	}
	if !found {
		body = whole
	}
	return a.readGroupList(log, parsed, body)
}

// readGroupList is readCheckgroups for the list alone, out of any MIME structure.
func (a *Service) readGroupList(log *slog.Logger, parsed article.Parsed, body []byte) (metadata.PendingControl, controlkeys.Names, bool) {
	none := metadata.PendingControl{}
	message, err := checkgroups.Parse(parsed.Headers.Get("Control"), body, a.checkgroupsLimits)
	if err != nil {
		// A body over the limits is left out on purpose, without a log line.
		if !errors.Is(err, checkgroups.ErrTooLarge) {
			logUnreadCheckgroups(log, parsed.MessageID, err)
		}
		return none, controlkeys.Names{}, false
	}
	if message.InvalidDescriptions > 0 {
		log.Info("checkgroups descriptions not used", "message-id", parsed.MessageID,
			"scope", logtext.Value(message.Scope.String()), "count", message.InvalidDescriptions,
			"reason", "they break the description rules")
	}
	names := controlkeys.Names{Scope: message.Scope}
	for _, group := range message.Groups {
		names.Groups = append(names.Groups, group.Name)
	}
	return metadata.PendingControl{
		Kind: "checkgroups", Scope: message.Scope.String(), MessageID: parsed.MessageID, Sender: controlSender(parsed), Posted: parsed.PostedAt,
		Checkgroups: &metadata.PendingCheckgroups{
			Serial: message.Serial, Skipped: message.Skipped, Groups: message.Groups,
		},
	}, names, true
}

// olderThanApplied reports whether a checkgroups is older than the last one
// applied for its scope, by its serial or for want of one, and logs it. The
// caller holds groupsMu.
func (a *Service) olderThanApplied(ctx context.Context, control metadata.PendingControl) (bool, error) {
	applied, err := a.controls.AppliedCheckgroupsSerial(ctx, control.Scope)
	if err != nil {
		return false, fmt.Errorf("read the serial of the applied checkgroups: %w", err)
	}
	serial := control.Checkgroups.Serial
	if !checkgroups.OlderSerial(serial, applied) {
		return false, nil
	}
	if serial == "" {
		serial = "none"
	}
	slog.Info("checkgroups older than the applied one, not listed", "message-id", control.MessageID,
		"scope", logtext.Value(control.Scope), "serial", logtext.Value(serial), "applied-serial", logtext.Value(applied))
	return true, nil
}

func logUnreadCheckgroups(log *slog.Logger, id string, reason error) {
	log.Info("checkgroups not read, not listed", "message-id", id, "reason", logtext.Error(reason))
}

// articleBody returns the body of a raw article, after the blank line
// that ends its headers; nil without one.
func articleBody(raw []byte) []byte {
	if end := bytes.Index(raw, []byte("\r\n\r\n")); end >= 0 {
		return raw[end+4:]
	}
	return nil
}

// pendingCheckgroups returns the pending checkgroups with a Message-ID, and its scope.
// found is false if nothing waits under it. Only valid names and descriptions get into a
// script or the catalogue, so one that lists anything else is refused.
func (a *Service) pendingCheckgroups(ctx context.Context, id string) (control metadata.PendingControl, scope checkgroups.Scope, found bool, err error) {
	control, found, err = a.controls.PendingControl(ctx, id)
	if err != nil || !found {
		return control, scope, false, err
	}
	cg := control.Checkgroups
	if cg == nil {
		return control, scope, true, fmt.Errorf("%q is a pending %s, not a checkgroups", id, control.Kind)
	}
	if scope, err = checkgroups.ParseScope(control.Scope); err != nil {
		return control, scope, true, err
	}
	for _, group := range cg.Groups {
		if !groups.ValidName(group.Name) || !scope.Contains(group.Name) || groups.CheckDescription(group.Description) != nil {
			return control, scope, true, fmt.Errorf("pending checkgroups %q lists an invalid group %q", id, group.Name)
		}
	}
	return control, scope, true, nil
}

// CheckgroupsScript prints the shell script that applies the pending
// checkgroups args names to the catalogue inside its scope, and then
// dismisses it. binary is the gonn the script runs unless GONN is set. It
// changes nothing.
func (a *Service) CheckgroupsScript(ctx context.Context, args []string, binary string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected one pending control Message-ID")
	}
	control, scope, found, err := a.pendingCheckgroups(ctx, args[0])
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("no pending group control message %q", args[0])
	}
	site, err := filepath.Abs(a.site)
	if err != nil {
		return "", err
	}
	cg, catalogue := control.Checkgroups, a.Groups()
	return checkgroups.Script(checkgroups.ScriptInput{
		Site: site, Binary: binary, MessageID: control.MessageID, Scope: scope, Serial: cg.Serial, Date: control.Posted,
		Sender: control.Sender, Signature: listedSignature(control.Signature).String(), Skipped: cg.Skipped, New: slices.Collect(checkgroups.NewCarriedSet(catalogue).NewIn(scope.String())),
		Comparison: checkgroups.Compare(catalogue, scope, cg.Groups),
	}), nil
}
