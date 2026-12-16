package admission

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"

	"gonn/internal/article"
	"gonn/internal/checkgroups"
	"gonn/internal/groups"
	"gonn/internal/metadata"
)

// isCheckgroups reports whether the article's one Control header is a
// checkgroups.
func isCheckgroups(parsed article.Parsed) bool {
	values := parsed.Headers.Values("Control")
	if len(values) != 1 {
		return false
	}
	command, _, _ := strings.Cut(strings.TrimLeft(values[0], " \t"), " ")
	command, _, _ = strings.Cut(command, "\t")
	return strings.EqualFold(command, "checkgroups")
}

// rememberCheckgroups makes an accepted checkgroups pending for its scope,
// in place of a pending checkgroups for the same scope that is older: a
// lower serial when both have one, otherwise an earlier Date; one without
// a serial never replaces one with a serial (RFC 5537 §5.2.3). One older
// than the last checkgroups applied for the scope, by its serial or for
// want of one, is not listed and is logged. Its body is
// the application/news-checkgroups entity, the whole body or inside
// multipart/mixed, or the whole body without MIME structure (§5.2.3). One
// that is not valid, has no scope, whose body exceeds the limits, or whose
// multipart/mixed body holds no such entity is not listed. It is listed
// even when it would change nothing, so the operator sees each one; the
// script then holds no change lines. Dropped descriptions are logged, and
// so is a checkgroups that cannot be read, except one over the limits.
func (a *Service) rememberCheckgroups(ctx context.Context, parsed article.Parsed, raw []byte) {
	if !article.ValidMessageID(parsed.MessageID) {
		return
	}
	body, found, err := article.Entity(parsed.Headers, articleBody(raw), "application/news-checkgroups")
	if err != nil {
		logUnreadCheckgroups(parsed.MessageID, err)
		return
	}
	if !found {
		body = articleBody(raw)
	}
	message, err := checkgroups.Parse(parsed.Headers.Get("Control"), body, a.checkgroupsLimits)
	if err != nil {
		// A body over the limits is left out on purpose, without a log line.
		if !errors.Is(err, checkgroups.ErrTooLarge) {
			logUnreadCheckgroups(parsed.MessageID, err)
		}
		return
	}
	if message.InvalidDescriptions > 0 {
		slog.Info("checkgroups descriptions not used", "message-id", parsed.MessageID,
			"scope", message.Scope.String(), "count", message.InvalidDescriptions,
			"reason", "they break the description rules")
	}
	sender := controlSender(parsed)
	// The lock keeps an approval of the scope from falling between the
	// check and the write.
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	applied, err := a.controls.AppliedCheckgroupsSerial(context.WithoutCancel(ctx), message.Scope.String())
	if err != nil {
		slog.Warn("read the applied checkgroups serial, checkgroups not listed", "message-id", parsed.MessageID, "error", err)
		return
	}
	if checkgroups.OlderSerial(message.Serial, applied) {
		serial := message.Serial
		if serial == "" {
			serial = "none"
		}
		slog.Info("checkgroups older than the applied one, not listed", "message-id", parsed.MessageID,
			"scope", message.Scope.String(), "serial", serial, "applied-serial", applied)
		return
	}
	a.putPendingControl(ctx, metadata.PendingControl{
		Kind: "checkgroups", Scope: message.Scope.String(), MessageID: parsed.MessageID, Sender: sender,
		Checkgroups: &metadata.PendingCheckgroups{
			Serial: message.Serial, Posted: parsed.PostedAt, Skipped: message.Skipped, Groups: message.Groups,
		},
	}, "scope", message.Scope.String())
}

func logUnreadCheckgroups(id string, reason error) {
	slog.Info("checkgroups not read, not listed", "message-id", id, "reason", reason)
}

// articleBody returns the body of a raw article, after the blank line
// that ends its headers; nil without one.
func articleBody(raw []byte) []byte {
	if end := bytes.Index(raw, []byte("\r\n\r\n")); end >= 0 {
		return raw[end+4:]
	}
	return nil
}

// CheckgroupsScript prints the shell script that applies the pending
// checkgroups args names to the catalogue inside its scope, and then
// dismisses it. binary is the gonn the script runs unless GONN is set. It
// changes nothing.
func (a *Service) CheckgroupsScript(ctx context.Context, args []string, binary string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected one pending control Message-ID")
	}
	id := args[0]
	control, found, err := a.controls.PendingControl(ctx, id)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("no pending group control message %q", id)
	}
	cg := control.Checkgroups
	if cg == nil {
		return "", fmt.Errorf("%q is a pending %s, not a checkgroups", id, control.Kind)
	}
	scope, err := checkgroups.ParseScope(control.Scope)
	if err != nil {
		return "", err
	}
	// Only validated names and descriptions may enter the script's change
	// lines.
	for _, group := range cg.Groups {
		if !groups.ValidName(group.Name) || !scope.Contains(group.Name) || groups.CheckDescription(group.Description) != nil {
			return "", fmt.Errorf("pending checkgroups %q lists an invalid group %q", id, group.Name)
		}
	}
	site, err := filepath.Abs(a.site)
	if err != nil {
		return "", err
	}
	catalogue := a.Groups()
	return checkgroups.Script(checkgroups.ScriptInput{
		Site: site, Binary: binary, MessageID: control.MessageID, Scope: scope, Serial: cg.Serial, Date: cg.Posted,
		Sender: control.Sender, Skipped: cg.Skipped, New: checkgroups.NewCarriedSet(catalogue).NewHierarchies(scope),
		Changes: checkgroups.Changes(catalogue, scope, cg.Groups),
	}), nil
}
