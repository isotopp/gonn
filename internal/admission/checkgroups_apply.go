package admission

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/isotopp/gonn/internal/checkgroups"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/metadata"
)

// CheckgroupsComparison is the reply of controlmsg.compare: a pending checkgroups and what
// it would change, as its script has it. It has all changes, which can be tens of
// thousands, so it says of each only what is needed.
type CheckgroupsComparison struct {
	Message ListedControl `json:"message"`
	// Mark stands for all of Differences. Whoever applies some of them sends it back.
	Mark string `json:"mark"`
	// Listed is the number of groups in the message, and Skipped that of the lines that
	// gonn did not use.
	Listed  int `json:"listed"`
	Skipped int `json:"skipped"`
	Differences
}

// Differences are what a checkgroups would change, each sorted by name. It has nothing of
// the groups outside the scope.
type Differences struct {
	// Add has the groups as they would be.
	Add []ListedGroup `json:"add"`
	// Remove and Moderate have them as they are. Each in Moderate would get the other
	// moderation.
	Remove   []ListedGroup           `json:"remove"`
	Moderate []ListedGroup           `json:"moderate"`
	Describe []DescriptionDifference `json:"describe"`
	// LeftOut has the groups whose listed description cannot be used.
	LeftOut []string `json:"descriptions_left_out"`
}

// DescriptionDifference is the present description of a group, and the listed one.
type DescriptionDifference struct {
	Name   string `json:"name"`
	Before string `json:"before,omitempty"`
	After  string `json:"after"`
}

func differencesOf(comparison checkgroups.Comparison) Differences {
	d := Differences{Add: []ListedGroup{}, Remove: []ListedGroup{}, Moderate: []ListedGroup{}, Describe: []DescriptionDifference{}, LeftOut: []string{}}
	for _, change := range comparison.Changes {
		switch change.Command {
		case checkgroups.Add:
			d.Add = append(d.Add, listedGroup(groups.Group{Name: change.Name, Moderated: change.Moderated, Description: change.Description}))
		case checkgroups.Remove:
			d.Remove = append(d.Remove, listedGroup(change.Before))
		case checkgroups.Moderate:
			d.Moderate = append(d.Moderate, listedGroup(change.Before))
		case checkgroups.Describe:
			d.Describe = append(d.Describe, DescriptionDifference{Name: change.Name, Before: change.Before.Description, After: change.Description})
		}
	}
	d.LeftOut = append(d.LeftOut, comparison.LeftOut...)
	return d
}

// mark is a hash of what the page shows of the differences, and of the message that they
// belong to.
func (d Differences) mark(id string) (string, error) {
	body, err := json.Marshal([]any{id, d})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(body)
	return base64.RawURLEncoding.EncodeToString(sum[:16]), nil
}

// CompareCheckgroups compares the pending checkgroups that args name with the catalogue. It
// changes nothing.
func (a *Service) CompareCheckgroups(ctx context.Context, args []string) (CheckgroupsComparison, error) {
	if len(args) != 1 {
		return CheckgroupsComparison{}, errors.New("expected one pending control Message-ID")
	}
	message, scope, found, err := a.pendingCheckgroups(ctx, args[0])
	if err != nil {
		return CheckgroupsComparison{}, err
	}
	if !found {
		return CheckgroupsComparison{}, errNoLongerWaits
	}
	catalogue, cg := a.Groups(), message.Checkgroups
	differences := differencesOf(checkgroups.Compare(catalogue, scope, cg.Groups))
	mark, err := differences.mark(message.MessageID)
	return CheckgroupsComparison{
		Message: a.listOne(catalogue, message, false), Mark: mark, Listed: len(cg.Groups), Skipped: cg.Skipped, Differences: differences,
	}, err
}

var (
	errNoLongerWaits = errors.New("this checkgroups no longer waits: somebody decided on it, or a newer one took its place; nothing was changed")
	errNotAsCompared = errors.New("something in the comparison has changed since the page showed it; nothing was changed")
)

// ApplyCheckgroups makes the chosen changes of a pending checkgroups with one write of
// groups.yaml, then records the message as applied, as the two commands of its script do.
// args are the Message-ID, the numbers of groups to add, to remove, to moderate and to
// describe, that of the changes left out, the mark of the comparison that was shown, and
// the choice as JSON (checkgroups.Choice). The numbers are for the journal, and must be
// those of the choice.
//
// If the comparison is not the one that was shown, or anything else is wrong, nothing is
// changed. Two stores are written, and the catalogue first. So if gonn stops between them,
// or the second write fails, the groups are changed and the message still waits, with a
// comparison that has only what was left out. Applying that again, also with nothing
// chosen, records the message. The other order could record a message whose changes were
// never made, and nobody would see it again.
func (a *Service) ApplyCheckgroups(ctx context.Context, args []string) (string, error) {
	if len(args) != 8 {
		return "", errors.New("expected a Message-ID, five numbers, a mark and a choice")
	}
	id, numbers, shown := args[0], args[1:6], args[6]
	var choice checkgroups.Choice
	decoder := json.NewDecoder(bytes.NewReader([]byte(args[7])))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&choice); err != nil {
		return "", fmt.Errorf("the choice is not valid: %v", err)
	}
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	message, scope, found, err := a.pendingCheckgroups(ctx, id)
	if err != nil {
		return "", err
	}
	if !found {
		return "", errNoLongerWaits
	}
	comparison := checkgroups.Compare(a.groups, scope, message.Checkgroups.Groups)
	if mark, err := differencesOf(comparison).mark(id); err != nil {
		return "", err
	} else if mark != shown {
		return "", errNotAsCompared
	}
	chosen, err := comparison.Choose(choice)
	if err != nil {
		return "", err
	}
	counts, left := checkgroups.CountsOf(chosen), len(comparison.Changes)-len(chosen)
	for i, number := range []int{counts.Add, counts.Remove, counts.Moderate, counts.Describe, left} {
		if numbers[i] != strconv.Itoa(number) {
			return "", errors.New("the numbers are not those of the choice; nothing was changed")
		}
	}
	// It would be found out only after the groups were changed.
	if !a.state.WritesStores() {
		return "", &control.Refusal{Words: "gonn cannot write to its database until it is started again, so nothing was changed; its log has the reason",
			Cause: errors.New(a.state.Snapshot().Reason)}
	}
	if len(chosen) > 0 {
		var lines strings.Builder
		for _, change := range chosen {
			lines.WriteString(change.String() + "\n")
		}
		change, problems, err := changeGroups(a.groups, lines.String())
		if len(problems) > 0 {
			return "", fmt.Errorf("%d invalid changes, nothing was changed; the first: %s", len(problems), problems[0])
		}
		if err != nil {
			return "", err
		}
		if err := a.saveGroups(change.next); err != nil {
			return "", err
		}
		control.NameThings(ctx, change.names())
		logRemoved(change.removed)
		a.recordGroupChanges(change.added, change.removed, metadata.CreatorOperator)
	}
	if err := a.recordAppliedControl(ctx, message, []string{id}); err != nil {
		slog.Error("record a checkgroups as applied, after its changes were made", "message-id", id, "changes", len(chosen), "error", err)
		return "", &control.Refusal{Words: fmt.Sprintf("%d changes to the groups were made, but the message could not be recorded as applied, so it still waits; "+
			"the log has the reason, and applying what is left records it", len(chosen)), Cause: err}
	}
	return fmt.Sprintf("applied %d changes: %d added, %d removed, %d moderation set, %d descriptions set; %d left out\n",
		len(chosen), counts.Add, counts.Remove, counts.Moderate, counts.Describe, left), nil
}
