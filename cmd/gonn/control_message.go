package main

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"gonn/internal/article"
	"gonn/internal/groups"
	"gonn/internal/sitefile"
)

type groupControlMessage struct {
	MessageID string `yaml:"message-id"`
	Command   string `yaml:"command"`
	Group     string `yaml:"group"`
	Moderated bool   `yaml:"moderated,omitempty"`
}

func groupControlFromArticle(parsed article.Parsed) (groupControlMessage, bool) {
	message := groupControlMessage{MessageID: parsed.MessageID}
	values := parsed.Headers.Values("Control")
	if len(values) != 1 {
		return message, false
	}
	args := strings.FieldsFunc(values[0], func(r rune) bool { return r == ' ' || r == '\t' })
	if len(args) < 2 || len(args) > 3 {
		return message, false
	}
	message.Command = strings.ToLower(args[0])
	message.Group = args[1]
	if len(args) == 3 {
		if message.Command != "newgroup" || !strings.EqualFold(args[2], "moderated") {
			return message, false
		}
		message.Moderated = true
	}
	return message, message.valid()
}

func (m groupControlMessage) valid() bool {
	return article.ValidMessageID(m.MessageID) && groups.ValidName(m.Group) &&
		(m.Command == "newgroup" || m.Command == "rmgroup" && !m.Moderated)
}

func validateGroupControlMessages(messages []groupControlMessage) error {
	seen := make(map[string]struct{}, len(messages))
	for _, message := range messages {
		if !message.valid() {
			return fmt.Errorf("invalid pending group control message %q", message.MessageID)
		}
		if _, exists := seen[message.MessageID]; exists {
			return fmt.Errorf("duplicate pending group control Message-ID %q", message.MessageID)
		}
		seen[message.MessageID] = struct{}{}
	}
	return nil
}

// rememberGroupControl runs only after ordinary admission has succeeded. A
// review-store write error leaves acceptance and downstream relay intact.
func (s *controlServer) rememberGroupControl(parsed article.Parsed) {
	message, ok := groupControlFromArticle(parsed)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, exists := s.groups.Lookup(message.Group)
	if message.Command == "newgroup" && exists && current.Moderated == message.Moderated ||
		message.Command == "rmgroup" && !exists ||
		slices.ContainsFunc(s.groupControls, func(pending groupControlMessage) bool {
			return pending.MessageID == message.MessageID
		}) {
		return
	}
	pending := append(slices.Clone(s.groupControls), message)
	if err := s.saveGroupReview(s.groups, pending); err != nil {
		slog.Warn("save pending group control after article acceptance", "message-id", message.MessageID, "error", err)
	}
}

// saveGroupReview publishes the catalogue and pending approvals in a single
// atomic replacement. The caller holds the control mutex.
func (s *controlServer) saveGroupReview(catalogue groups.Catalogue, pending []groupControlMessage) error {
	contents := groupFileContents{Groups: catalogue.Entries(), Pending: pending}
	if err := sitefile.ReplaceYAML(sitefile.Path(s.site, groupFile), contents); err != nil {
		return err
	}
	s.groups = catalogue
	s.groupControls = pending
	return nil
}

func (s *controlServer) listGroupControlMessages() string {
	var output strings.Builder
	for _, message := range s.groupControls {
		fmt.Fprintf(&output, "%s\t%s %s", message.MessageID, message.Command, message.Group)
		if message.Moderated {
			output.WriteString(" moderated")
		}
		output.WriteByte('\n')
	}
	return output.String()
}

func (s *controlServer) reviewGroupControlMessage(args []string, approve bool) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected one pending control Message-ID")
	}
	id := args[0]
	index := slices.IndexFunc(s.groupControls, func(message groupControlMessage) bool {
		return message.MessageID == id
	})
	if index < 0 {
		return "", fmt.Errorf("no pending group control message %q", id)
	}

	catalogue := s.groups
	message := s.groupControls[index]
	if approve {
		if message.Command == "newgroup" {
			next, err := catalogue.WithGroup(groups.Group{Name: message.Group, Moderated: message.Moderated})
			if err != nil {
				return "", err
			}
			catalogue = next
		} else {
			catalogue = catalogue.WithoutGroup(message.Group)
		}
	}
	pending := slices.Delete(slices.Clone(s.groupControls), index, index+1)
	if err := s.saveGroupReview(catalogue, pending); err != nil {
		return "", err
	}
	return id + "\n", nil
}

func groupControlCommand(site *string) *cobra.Command {
	command := &cobra.Command{Use: "controlmsg", Short: "Review pending group control messages"}
	for _, action := range []struct {
		name, usage, short string
		args               cobra.PositionalArgs
	}{
		{"list", "list", "List pending group control messages", cobra.NoArgs},
		{"approve", "approve <message-id>", "Apply a pending proposal to the local catalogue", cobra.ExactArgs(1)},
		{"ignore", "ignore <message-id>", "Dismiss a pending proposal", cobra.ExactArgs(1)},
	} {
		command.AddCommand(&cobra.Command{
			Use:   action.usage,
			Short: action.short,
			Args:  action.args,
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, controlRequest{Action: "controlmsg." + action.name, Args: args})
			},
		})
	}
	return command
}
