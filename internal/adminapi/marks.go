package adminapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"slices"
	"time"

	"github.com/isotopp/gonn/internal/control"
)

const (
	// MarkHeader has the mark of the state that the page showed, in a call that
	// changes one thing.
	MarkHeader = "Gonn-Mark"
	// noMark is the mark of a thing that is not there. Whoever makes a new one sends
	// it.
	noMark = "none"
	// turnWait is how long a change waits for the one before it.
	turnWait = 10 * time.Second
)

// kind is a kind of thing that can be changed, such as the accounts of readers.
type kind struct {
	// name is that of the wildcard for the thing in the paths of its calls, as in
	// /readers/{reader}. What stands there is the key of the thing. The paths of a
	// single thing, such as the junk list, have none, and its key is empty.
	name   string
	single bool
	// state returns what the app shows of a thing, and nil if there is none with
	// the key. It is sent to the browser, and its JSON is what is marked:
	//
	//   - It has all that a change could overwrite or that somebody decides by.
	//   - It has nothing that changes by itself, such as the length of a queue. The
	//     app gets that beside the state.
	//   - It has no secret, and nothing made from one, only whether there is one.
	//     So another password alone does not change the mark.
	state func(c *call, key string) (any, error)
	// actions are those that state runs. They only read.
	actions []string
}

// marked is a state with its mark, as the app gets it.
type marked struct {
	Mark  string          `json:"mark"`
	State json.RawMessage `json:"state"`
}

// mark returns a state, as the function state gives it, with its mark. A list has
// one for each of its things. The mark is a hash of the JSON, so it stays the same
// when gonn starts again, and says nothing that the state does not say.
func (k kind) mark(key string, state any) (marked, error) {
	body, err := json.Marshal(state)
	if err != nil {
		return marked{}, err
	}
	if string(body) == "null" {
		return marked{noMark, body}, nil
	}
	whole, err := json.Marshal([]any{k.name, key, json.RawMessage(body)})
	if err != nil {
		return marked{}, err
	}
	sum := sha256.Sum256(whole)
	return marked{base64.RawURLEncoding.EncodeToString(sum[:16]), body}, nil
}

func (k kind) present(c *call, key string) (marked, error) {
	state, err := k.state(c, key)
	if err != nil {
		return marked{}, err
	}
	return k.mark(key, state)
}

// show answers with the thing that the path names, and its mark.
func show(k kind) work[none] {
	return do(func(c *call, _ none) (any, error) {
		present, err := k.present(c, c.PathValue(k.name))
		if err == nil && present.Mark == noMark {
			return nil, errNotFound
		}
		return present, err
	}, k.actions...)
}

// changes is for a call that changes the thing that its path names, or makes it. The
// call runs only if MarkHeader has the mark of the present state.
func changes(k kind) option {
	return func(r *registration) { r.marking, r.kind = r.marking+1, &k }
}

// changesEach is for a call that changes several things, whose marks are in its
// input. It calls call.check before the action for each.
func changesEach(k kind) option {
	return func(r *registration) { r.marking, r.kind, r.each = r.marking+1, &k, true }
}

// unmarked is for a call that changes something without looking at a mark. The reason
// is for whoever reads the registration, such as that the action itself compares what
// was shown.
func unmarked(reason string) option {
	return func(r *registration) {
		if reason != "" {
			r.marking++
		}
	}
}

func changesSite(action string) bool {
	known, _ := control.ActionOf(action)
	return known.Effect == control.Changes
}

// checkMarking panics unless a call that changes something says in one way how its
// thing is marked, and no other call does.
func (r *registration) checkMarking() {
	want := 0
	if slices.ContainsFunc(r.actions, changesSite) {
		want = 1
	}
	switch {
	case r.marking < want:
		panic(r.pattern + " changes something; register it with changes, changesEach, or unmarked and a reason")
	case r.marking > want:
		panic(r.pattern + " says more than once how its thing is marked, or changes nothing")
	case r.kind == nil:
		return
	case slices.ContainsFunc(r.kind.actions, changesSite):
		panic(r.pattern + ": reading the state of a " + r.kind.name + " changes something")
	case !r.each && !r.kind.single && !hasWildcard(r.pattern, r.kind.name):
		panic(r.pattern + " does not name the " + r.kind.name)
	}
}

// check returns an error with the present state unless mark is still the mark of the
// thing with the key. It allows the call the next action that changes something.
func (c *call) check(key, mark string) error {
	c.checked = false
	if mark == "" {
		return errNoMark
	}
	present, err := c.entry.kind.present(c, key)
	if err != nil {
		return err
	}
	if present.Mark != mark {
		return errChanged(present)
	}
	c.checked = true
	return nil
}

// takeTurn waits until no other change through the web is at work. The turn is held
// from the check to the end of the action, also when the browser has gone.
func (s *Service) takeTurn(ctx context.Context) (*place, error) {
	return take(ctx, s.turn, errTurnTaken)
}

// take waits at most turnWait for a place among all, and returns the error full if there
// is none.
func take(ctx context.Context, all chan struct{}, full error) (*place, error) {
	wait, cancel := context.WithTimeout(ctx, turnWait)
	defer cancel()
	select {
	case all <- struct{}{}:
		return newPlace(all), nil
	case <-wait.Done():
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, full
	}
}
