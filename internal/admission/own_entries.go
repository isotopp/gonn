package admission

import (
	"strconv"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/metadata"
)

// enterOwn enters in the journal what the Service did by itself, in the words of the action
// with which somebody else does the same. named are the things that it was about, beside
// those in req. It never waits, so the caller may hold any lock.
func (a *Service) enterOwn(req control.Request, output string, err error, named ...string) {
	a.journal.Enter(ownEntry(req, output, err, named...))
}

func ownEntry(req control.Request, output string, err error, named ...string) metadata.JournalEntry {
	failure := ""
	if err != nil {
		failure = err.Error()
	}
	what := control.Describe(req, failure, func(string) bool { return false }, named...).WithResult(req.Action, output)
	return metadata.JournalEntry{Kind: metadata.OwnEntry, By: control.ByGonn, Action: req.Action,
		About: what.About, AboutCount: what.Count, Details: what.Details, Error: what.Error}
}

// enterApplied enters a genuine control message that changed the catalogue. One without an
// effect is only in the log.
func (a *Service) enterApplied(message metadata.PendingControl, change catalogueChange, before groups.Catalogue) {
	names := change.names()
	if len(names) == 0 {
		return
	}
	entry := ownEntry(control.Request{Action: "controlmsg.approve", Args: []string{message.MessageID}}, "", nil, names...)
	if message.Checkgroups != nil {
		entry.Action = "controlmsg.apply-checkgroups"
		entry.Details = "add=" + strconv.Itoa(len(change.added)) + " remove=" + strconv.Itoa(len(change.removed)) +
			" change=" + strconv.Itoa(len(change.changed())) + " "
	} else {
		entry.Details = "command=" + message.Kind + " "
		values := func(catalogue groups.Catalogue) []control.Value {
			group, found := catalogue.Lookup(message.Scope)
			if !found {
				return nil
			}
			return GroupValues(group)
		}
		entry.Old, entry.New = control.Changed(values(before), values(change.next))
	}
	entry.Details += "key=" + message.Signature.Key
	a.journal.Enter(entry)
}

// GroupValues are the properties of a group for the journal.
func GroupValues(group groups.Group) []control.Value {
	values := []control.Value{{Name: "moderated", Text: strconv.FormatBool(group.Moderated)}, {Name: "description", Text: group.Description}}
	if group.Submission != "" { // Only a moderated group has one.
		values = append(values, control.Value{Name: "submission", Text: string(group.Submission)})
	}
	return values
}
