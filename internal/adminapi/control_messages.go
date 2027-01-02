package adminapi

import (
	"encoding/json"
	"strconv"

	"github.com/isotopp/gonn/internal/control"
)

const (
	// maxListed is how many control messages a list has. The newgroups for groups
	// that the site does not carry come last, and anybody can send any number.
	maxListed = 1000
	// maxDecided is how many messages one call decides on. Each approval writes
	// groups.yaml.
	maxDecided = 100
)

// registerControlMessages registers the calls for the review list of group control
// messages.
func registerControlMessages(s *Service) {
	handle(s, "GET /control-messages", do(listControlMessages, "controlmsg.list"))
	handle(s, "GET /control-messages/{message}", do(getControlMessage, append(controlMessages.actions, "controlmsg.show")...))
	handle(s, "GET /control-messages/{message}/checkgroups", do(compareCheckgroups, append(controlMessages.actions, "controlmsg.compare")...))
	handle(s, "POST /control-messages/{message}/checkgroups", do(applyCheckgroups, "controlmsg.apply-checkgroups"),
		unmarked("the action compares again and looks at the mark under its own lock, since a command could change a group after a check here"),
		// The choice can name half of all groups that a site carries.
		bodyLimit(control.RequestSize))
	handle(s, "POST /control-messages/approve", decide("controlmsg.approve"), changesEach(controlMessages))
	handle(s, "POST /control-messages/ignore", decide("controlmsg.ignore"), changesEach(controlMessages))
}

// controlMessages are the pending control messages, by Message-ID. The state has what
// approving the message would do, so it changes when somebody changes the group.
var controlMessages = kind{name: "message", actions: []string{"controlmsg.find"}, state: func(c *call, key string) (any, error) {
	data, err := c.run("controlmsg.find", key)
	if err != nil {
		return nil, err
	}
	var found struct {
		Message json.RawMessage `json:"message"`
	}
	err = json.Unmarshal(data, &found)
	return found.Message, err
}}

// controlMessageList is the answer of GET /control-messages.
type controlMessageList struct {
	// Count is the number of all that wait, of which Messages has the first.
	Count    int      `json:"count"`
	Messages []marked `json:"messages"`
	// Applied has the last checkgroups applied for each scope, by scope.
	Applied json.RawMessage `json:"applied_checkgroups"`
}

func listControlMessages(c *call, _ none) (any, error) {
	data, err := c.run("controlmsg.list", strconv.Itoa(maxListed))
	if err != nil {
		return nil, err
	}
	var list struct {
		Count   int               `json:"pending_count"`
		Pending []json.RawMessage `json:"pending"`
		Applied json.RawMessage   `json:"applied_checkgroups"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	answer := controlMessageList{Count: list.Count, Messages: make([]marked, len(list.Pending)), Applied: list.Applied}
	for i, message := range list.Pending {
		var id struct {
			MessageID string `json:"message_id"`
		}
		if err := json.Unmarshal(message, &id); err != nil {
			return nil, err
		}
		if answer.Messages[i], err = controlMessages.mark(id.MessageID, message); err != nil {
			return nil, err
		}
	}
	return answer, nil
}

// controlMessageDetails is a message with its mark, and beside that what does not
// change with a decision about it.
type controlMessageDetails struct {
	marked
	Checkgroups  json.RawMessage `json:"checkgroups,omitempty"`
	Article      json.RawMessage `json:"article"`
	ArticleError string          `json:"article_error,omitempty"`
}

func getControlMessage(c *call, _ none) (any, error) {
	id := c.PathValue("message")
	found, err := controlMessages.state(c, id)
	if err != nil {
		return nil, err
	} else if string(found.(json.RawMessage)) == "null" {
		return nil, errNotFound
	}
	data, err := c.run("controlmsg.show", id)
	if err != nil {
		return nil, err
	}
	var details struct {
		controlMessageDetails
		Message json.RawMessage `json:"message"`
	}
	if err := json.Unmarshal(data, &details); err != nil {
		return nil, err
	}
	// The mark is that of the list, which a decision is compared with. The page has all of
	// a long scope, and the list does not.
	details.marked, err = controlMessages.mark(id, found)
	details.State = details.Message
	return details.controlMessageDetails, err
}

// decisions are the messages that a call approves or ignores, each with the mark of
// the state that the page showed.
type decisions struct {
	Messages []struct {
		MessageID string `json:"message_id"`
		Mark      string `json:"mark"`
	} `json:"messages"`
}

// decisionResults has a result for each of the decisions, in their order.
type decisionResults struct {
	Results []decisionResult `json:"results"`
}

type decisionResult struct {
	MessageID string `json:"message_id"`
	// Result is done, not_begun if the time was over before, or the code of an
	// error, with its text.
	Result string `json:"result"`
	Text   string `json:"text,omitempty"`
	// Present is the present state for the code changed.
	Present *marked `json:"present,omitempty"`
}

// decide runs the action for each message by itself. One that fails does not stop the
// others.
func decide(action string) work[decisions] {
	return do(func(c *call, in decisions) (any, error) {
		if len(in.Messages) == 0 || len(in.Messages) > maxDecided {
			return nil, badRequest("A request decides on 1 to " + strconv.Itoa(maxDecided) + " messages.")
		}
		answer := decisionResults{Results: make([]decisionResult, len(in.Messages))}
		for i, message := range in.Messages {
			result := &answer.Results[i]
			result.MessageID, result.Result = message.MessageID, "done"
			err := c.check(message.MessageID, message.Mark)
			if ended := c.ended(); ended == errStillRunning {
				result.Result, result.Text = "not_begun", "There was no time left for this one. Nothing was changed. Try again."
				continue
			} else if ended != nil {
				return nil, ended // Nobody is there to read an answer.
			}
			if err == nil {
				_, err = c.run(action, message.MessageID)
			}
			if err != nil {
				failure := describeError(c.Pattern, err)
				result.Result, result.Text, result.Present = failure.code, failure.text, failure.present
			}
		}
		return answer, nil
	}, action)
}

// compareCheckgroups answers with all that a checkgroups would change. Another message has
// no such page.
func compareCheckgroups(c *call, _ none) (any, error) {
	id := c.PathValue("message")
	state, err := controlMessages.state(c, id)
	if err != nil {
		return nil, err
	}
	var message *struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(state.(json.RawMessage), &message); err != nil {
		return nil, err
	}
	if message == nil || message.Command != "checkgroups" {
		return nil, errNotFound
	}
	return c.run("controlmsg.compare", id)
}

// checkgroupsChoice are the changes that somebody chose of a comparison.
type checkgroupsChoice struct {
	// Mark is that of the comparison that the page showed.
	Mark string `json:"mark"`
	// Choice says for each part which changes, or which ones not (checkgroups.Choice).
	Choice json.RawMessage `json:"choice"`
	// Counts are the numbers that the page showed. gonn refuses if the choice has others.
	Counts struct {
		Add      int `json:"add"`
		Remove   int `json:"remove"`
		Moderate int `json:"moderate"`
		Describe int `json:"describe"`
		LeftOut  int `json:"left_out"`
	} `json:"counts"`
}

func applyCheckgroups(c *call, in checkgroupsChoice) (any, error) {
	if in.Mark == "" {
		return nil, errNoMark
	}
	if len(in.Choice) == 0 {
		return nil, badRequest("The request does not say which changes to make.")
	}
	args := []string{c.PathValue("message")}
	for _, count := range []int{in.Counts.Add, in.Counts.Remove, in.Counts.Moderate, in.Counts.Describe, in.Counts.LeftOut} {
		args = append(args, strconv.Itoa(count))
	}
	return c.run("controlmsg.apply-checkgroups", append(args, in.Mark, string(in.Choice))...)
}
