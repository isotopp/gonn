package adminapi

import (
	"encoding/json"
	"strings"

	"github.com/isotopp/gonn/internal/controlkeys"
)

// controlKeys are the keys that sign group control messages, by fingerprint. A key is
// looked up as the actions do it, which also take a part of the fingerprint. So
// nobody can say of a key that is there that there is none.
var controlKeys = kind{name: "key", actions: []string{"controlkey.list"}, state: func(c *call, name string) (any, error) {
	list, err := listControlKeys(c)
	if err != nil {
		return nil, err
	}
	key, err := list.Find(name)
	if err != nil {
		return nil, nil // No key, or no name of one.
	}
	return controlKeyState(key), nil
}}

func registerControlKeys(s *Service) {
	handle(s, "GET /control-keys", do(getControlKeys, controlKeys.actions...))
	handle(s, "GET /control-keys/{key}", show(controlKeys))
	handle(s, "POST /control-keys/look", act("controlkey.look", func(_ *call, in offeredKey) []string { return []string{in.File, in.Pattern} }))
	handle(s, "PUT /control-keys/{key}", do(takeControlKey, "controlkey.import"), changes(controlKeys))
	handle(s, "POST /control-keys/{key}/enable", act("controlkey.enable", namedControlKey), changes(controlKeys))
	handle(s, "POST /control-keys/{key}/disable", act("controlkey.disable", namedControlKey), changes(controlKeys))
	handle(s, "POST /control-keys/{key}/pattern", act("controlkey.pattern", func(c *call, in keyPattern) []string {
		return []string{c.PathValue("key"), in.Pattern}
	}), changes(controlKeys))
	handle(s, "DELETE /control-keys/{key}", act("controlkey.remove", namedControlKey), changes(controlKeys))
	handle(s, "POST /control-keys/defaults", act("controlkey.defaults", noArguments), unmarked("it changes no key that is there"))
	handle(s, "POST /control-keys/refresh", job("controlkey.refresh", noArguments), unmarked("it only adds to a key what its owner has published"))
}

func namedControlKey(c *call, _ none) []string { return []string{c.PathValue("key")} }

func listControlKeys(c *call) (list controlkeys.List, err error) {
	data, err := c.run("controlkey.list")
	if err == nil {
		err = json.Unmarshal(data, &list)
	}
	return list, err
}

// controlKeyState leaves out the validity. A key expires by itself, which is no change
// that somebody made.
func controlKeyState(key controlkeys.Info) controlkeys.Info {
	key.Validity = ""
	return key
}

// listedControlKey is a key with its mark, and beside it whether it is revoked or
// expired.
type listedControlKey struct {
	marked
	Validity string `json:"validity,omitempty"`
}

func getControlKeys(c *call, _ none) (any, error) {
	list, err := listControlKeys(c)
	if err != nil {
		return nil, err
	}
	answer := struct {
		Keys []listedControlKey `json:"keys"`
	}{[]listedControlKey{}}
	for _, key := range list.Keys {
		state, err := controlKeys.mark(key.Fingerprint, controlKeyState(key))
		if err != nil {
			return nil, err
		}
		answer.Keys = append(answer.Keys, listedControlKey{state, key.Validity})
	}
	return answer, nil
}

// offeredKey is a key file with the groups that the key is to be good for. The file
// is in base64, since it may be binary.
type offeredKey struct {
	File    string `json:"file"`
	Pattern string `json:"pattern"`
}

// takenKey is an offeredKey that was looked at. Shown is from the answer to that. The
// action itself compares it with the file and the groups.
type takenKey struct {
	offeredKey
	Shown string `json:"shown"`
}

func takeControlKey(c *call, in takenKey) (any, error) {
	if !strings.HasPrefix(in.Shown, c.PathValue("key")+" ") {
		return nil, badRequest("The key was not looked at before.")
	}
	return c.run("controlkey.import", in.File, in.Pattern, in.Shown)
}

type keyPattern struct {
	Pattern string `json:"pattern"`
}
