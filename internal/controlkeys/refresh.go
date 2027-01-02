package controlkeys

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/keysource"
	"github.com/isotopp/gonn/internal/pgpcontrol"
)

// Refresh is what came of fetching the published copies of a site's keys.
type Refresh struct {
	// Keys has each key of the site, in the order of the list.
	Keys []Refreshed `json:"keys"`
}

// Refreshed is one key of the site, and what was found of it.
type Refreshed struct {
	// Key is the key as it is now.
	Key    Info          `json:"key"`
	Result RefreshResult `json:"result"`
	// Address is where the key was looked for, or empty if gonn knows no address.
	Address string `json:"address"`
	// Reason says why it failed, or what else is there to look at.
	Reason string `json:"reason"`
	// New are other keys there that claim to be for the same hierarchy. None is
	// installed: anyone can make a key with the same names.
	New []NewKey `json:"new"`
}

// RefreshResult is what a refresh did with a key.
type RefreshResult string

// The results. After a failure, the key is as it was.
const (
	RefreshUnchanged RefreshResult = "unchanged"
	RefreshUpdated   RefreshResult = "updated"
	RefreshNotFound  RefreshResult = "not_found"
	RefreshFailed    RefreshResult = "failed"
	RefreshNoAddress RefreshResult = "no_address"
	// RefreshMayBeRevoked is for a copy with a revocation that gonn cannot check.
	// The key stays on: else whoever controls the server could switch it off.
	RefreshMayBeRevoked RefreshResult = "may_be_revoked"
)

// NewKey is a key that Import takes, with File in base64, the groups of the old
// key, and Shown.
type NewKey struct {
	Offer
	File string `json:"file"`
}

// maxNewKeys is how many new keys are offered for one key of the site.
const maxNewKeys = 5

// Addresses returns where the keys of the site are published, as far as gonn knows
// it, each once.
func (s Set) Addresses() []string {
	var list []string
	for _, key := range s.sorted() {
		if known, ok := published(key); ok && !slices.Contains(list, known.Address) {
			list = append(list, known.Address)
		}
	}
	return list
}

func published(key Key) (keysource.Key, bool) {
	list := keysource.Keys()
	at := slices.IndexFunc(list, func(known keysource.Key) bool { return known.Is(key.Key) })
	if at < 0 {
		return keysource.Key{}, false
	}
	return list[at], true
}

// Refresh joins the published copies in answers with the keys of the site. Patterns
// and states stay. It saves nothing: SaveRefreshed does. A large key can take it
// some seconds.
func (s Set) Refresh(answers []keysource.Answer, now time.Time) (Set, Refresh) {
	next, result := s, Refresh{Keys: []Refreshed{}}
	for _, key := range s.sorted() {
		one := s.refreshKey(&key, answers)
		if one.Result == RefreshUpdated {
			next = next.with(key)
		}
		one.Key = key.info()
		one.Key.Validity = key.validity(now)
		result.Keys = append(result.Keys, one)
	}
	return next, result
}

// SaveRefreshed saves next, which Refresh made from the set from, and returns it. It
// refuses that if s, the present set, is no longer the set from.
func (s Set) SaveRefreshed(site string, from, next Set) (Set, error) {
	if !s.same(from) {
		return s, errors.New("the keys were changed during the refresh, so it changed nothing; refresh them again")
	}
	if next.same(s) {
		return s, nil
	}
	if err := s.checkLoaded(site); err != nil {
		return s, err
	}
	if err := next.saveKeyring(site); err != nil {
		return s, err
	}
	return next, nil
}

func (s Set) same(other Set) bool {
	return maps.EqualFunc(s.keys, other.keys, func(a, b Key) bool {
		return a.Pattern == b.Pattern && a.Enabled == b.Enabled && bytes.Equal(a.Data, b.Data)
	})
}

// refreshKey updates key, and says what it found. The result lacks the key.
func (s Set) refreshKey(key *Key, answers []keysource.Answer) Refreshed {
	one := Refreshed{Result: RefreshNoAddress, New: []NewKey{}}
	source, known := published(*key)
	if !known {
		return one
	}
	one.Address = source.Address
	at := slices.IndexFunc(answers, func(answer keysource.Answer) bool { return answer.Address == source.Address })
	if at < 0 { // The key came while gonn fetched the others.
		one.Result, one.Reason = RefreshFailed, "it was not asked for; refresh the keys again"
		return one
	}
	if err := answers[at].Err; err != nil {
		one.Result, one.Reason = RefreshFailed, err.Error()
		return one
	}
	copied, found, others := source.Find(answers[at].Keys)
	one.Result = RefreshNotFound
	if found {
		switch joined, err := key.Join(copied); {
		case errors.Is(err, pgpcontrol.ErrMayBeRevoked):
			one.Result = RefreshMayBeRevoked
			one.Reason = err.Error() + "; ask the administration of the hierarchy, and switch the key off if they have withdrawn it"
		case err != nil:
			one.Result, one.Reason = RefreshFailed, "the published copy is no use: "+err.Error()
		case bytes.Equal(joined.Data, key.Data):
			one.Result = RefreshUnchanged
		default:
			one.Result = RefreshUpdated
			key.Key = joined
		}
	}
	one.offer(s, *key, others)
	return one
}

// offer adds the keys in others that the site does not have, with the groups of
// key.
func (r *Refreshed) offer(s Set, key Key, others []pgpcontrol.Key) {
	note := func(format string, args ...any) {
		if r.Reason != "" {
			r.Reason += "; "
		}
		r.Reason += fmt.Sprintf(format, args...)
	}
	offered := map[string]bool{}
	left := 0
	for _, other := range others {
		if offered[other.Fingerprint] {
			continue
		}
		offered[other.Fingerprint] = true
		if other.Fingerprint == key.Fingerprint {
			note("there is also a key with the same fingerprint and another size, %s; do not import it", other.Type)
			continue
		}
		if _, there := s.keys[other.Fingerprint]; there {
			continue
		}
		if len(r.New) == maxNewKeys {
			left++
			continue
		}
		if err := other.Unusable(); err != nil {
			note("the new key %s there is no use: %v", other.Fingerprint, err)
			continue
		}
		offer, err := s.Offer(other, key.Pattern)
		if err != nil {
			note("the new key %s there is no use: %v", other.Fingerprint, err)
			continue
		}
		r.New = append(r.New, NewKey{Offer: offer, File: base64.StdEncoding.EncodeToString(other.Data)})
	}
	if left > 0 {
		note("%d more new keys are there", left)
	}
}

// Updated returns the fingerprints of the keys that have changed.
func (r Refresh) Updated() []string {
	var list []string
	for _, one := range r.Keys {
		if one.Result == RefreshUpdated {
			list = append(list, one.Key.Fingerprint)
		}
	}
	return list
}

// Text has a line for each key, and more below it if there is more to say.
func (r Refresh) Text() string {
	if len(r.Keys) == 0 {
		return "no keys; gonn group control key defaults installs those that come with gonn\n"
	}
	var out strings.Builder
	for _, one := range r.Keys {
		fmt.Fprintf(&out, "%s: %s", one.Key, one.Result.words(one.Address))
		if one.Key.Validity != "" {
			fmt.Fprintf(&out, "; the key is %s", one.Key.Validity)
		}
		out.WriteByte('\n')
		if one.Reason != "" {
			fmt.Fprintf(&out, "  %s\n", one.Reason)
		}
		for _, other := range one.New {
			fmt.Fprintf(&out, "  a new key for %s, not installed: %s, %s, created %s, user IDs %s\n", other.Key.Pattern, other.Key.Fingerprint,
				other.Key.Type, other.Key.Created.Format(time.DateOnly), strings.Join(other.Key.UserIDs, ", "))
		}
	}
	return out.String()
}

func (r RefreshResult) words(address string) string {
	switch r {
	case RefreshNotFound:
		return "not found at " + address
	case RefreshFailed:
		return "failed, and left as it was"
	case RefreshMayBeRevoked:
		return "may be revoked, and left as it was"
	case RefreshNoAddress:
		return "left as it is; gonn does not know where it is published"
	default:
		return string(r)
	}
}

// PublishedValues are what the owners of keys can change in them, for the journal: how long
// they are good, whether they are revoked, and their names. fingerprints chooses the keys.
func (s Set) PublishedValues(fingerprints []string) []control.Value {
	var values []control.Value
	for _, fingerprint := range fingerprints {
		key, found := s.keys[fingerprint]
		if !found {
			continue
		}
		name := fingerprint[max(len(fingerprint)-16, 0):] // The entry has the whole one too.
		expires := "never"
		if !key.Expires.IsZero() {
			expires = key.Expires.UTC().Format(time.DateOnly)
		}
		values = append(values, control.Value{Name: name + ".expires", Text: expires},
			control.Value{Name: name + ".revoked", Text: strconv.FormatBool(key.Revoked)},
			control.Value{Name: name + ".names", Text: strings.Join(key.UserIDs, ","), List: true})
	}
	return values
}
