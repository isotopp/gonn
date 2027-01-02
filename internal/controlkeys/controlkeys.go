// Package controlkeys holds the public keys of a site that sign group control
// messages, each with the groups it is good for and whether it is on, and
// checks a message against them.
//
// The keys are in two files in the site directory. The keyring has the keys as
// OpenPGP programs read them, and the settings file has the patterns and states, one
// entry for each fingerprint. A key counts only if it is in both. The files are
// replaced one after the other, in the order that leaves a key without an entry
// if gonn is stopped between the two, and never an entry without a key.
package controlkeys

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/pgpcontrol"
	"github.com/isotopp/gonn/internal/sitefile"
)

const (
	// KeyringFile is the keyring in the site directory.
	KeyringFile = "control-keys.gpg"
	// SettingsFile is the file in the site directory with the pattern and
	// state of each key.
	SettingsFile = "control-keys.yaml"

	maxSettingsBytes = 1 << 20

	// strongBits is the least size of an RSA or DSA key that is still taken to be
	// safe for new signatures.
	strongBits = 2048
)

// Key is a public key with its settings.
type Key struct {
	pgpcontrol.Key
	// Pattern is a list of group patterns: the groups the key is good for.
	Pattern string
	Enabled bool

	policy groups.Policy
}

// Set is the keys of a site, by fingerprint. The zero Set has none. A Set does
// not change: a method that changes the keys saves the files in the site
// directory and returns the new Set. If it fails, it returns an error and the
// Set that the settings file has.
type Set struct {
	keys map[string]Key
}

// settings is the form of SettingsFile.
type settings struct {
	Keys map[string]entry `yaml:"keys"`
}

type entry struct {
	Pattern string `yaml:"pattern"`
	Enabled *bool  `yaml:"enabled"`
}

// Load reads the keys in the site directory. A site without the files has no
// keys. A key in the keyring without settings is left out.
func Load(site string) (Set, error) {
	path := filepath.Join(site, SettingsFile)
	file, found, err := loadSettings(path)
	if err != nil || !found {
		return Set{}, err
	}
	ring, err := loadKeyring(filepath.Join(site, KeyringFile))
	if err != nil {
		return Set{}, err
	}
	set := Set{keys: map[string]Key{}}
	for _, fingerprint := range slices.Sorted(maps.Keys(file.Keys)) {
		entry := file.Keys[fingerprint]
		public, ok := ring[fingerprint]
		if !ok {
			return Set{}, fmt.Errorf("%s: key %q is not in %s; give the whole fingerprint in upper case, or remove the entry", path, fingerprint, KeyringFile)
		}
		if entry.Enabled == nil {
			return Set{}, fmt.Errorf("%s: key %s needs enabled: true or false", path, fingerprint)
		}
		key, err := newKey(public, entry.Pattern, *entry.Enabled)
		if err != nil {
			return Set{}, fmt.Errorf("%s: key %s: %w", path, fingerprint, err)
		}
		set.keys[fingerprint] = key
	}
	return set, nil
}

// loadSettings reads the settings file at path. A missing one is not an error:
// found is false.
func loadSettings(path string) (file settings, found bool, err error) {
	data, found, err := sitefile.ReadText(path, "list of control keys", maxSettingsBytes)
	if err != nil || !found {
		return settings{}, false, err
	}
	decoder := yaml.NewDecoder(strings.NewReader(string(data)))
	decoder.KnownFields(true)
	// An empty file is refused, as a sign of damage; "keys: {}" has no keys.
	if err := decoder.Decode(&file); errors.Is(err, io.EOF) {
		return settings{}, false, fmt.Errorf("%s is empty", path)
	} else if err != nil {
		return settings{}, false, fmt.Errorf("%s: %w", path, err)
	}
	return file, true, nil
}

// checkLoaded refuses to save the keys over changes to either file that are not
// loaded. A key in the keyring without settings is none: it goes with a save, as
// after a removal that was not finished.
func (s Set) checkLoaded(site string) error {
	path := filepath.Join(site, SettingsFile)
	if err := sitefile.CheckLoaded(path, func() (bool, error) {
		file, _, err := loadSettings(path)
		if err != nil {
			return false, err
		}
		return maps.EqualFunc(file.Keys, s.keys, func(entry entry, key Key) bool {
			pattern, _, err := compilePattern(entry.Pattern)
			return err == nil && pattern == key.Pattern && entry.Enabled != nil && *entry.Enabled == key.Enabled
		}), nil
	}); err != nil {
		return err
	}
	path = filepath.Join(site, KeyringFile)
	return sitefile.CheckLoaded(path, func() (bool, error) {
		// To read large keys takes seconds, and the file is mostly as gonn wrote it.
		if data, _, err := sitefile.ReadText(path, "keyring", pgpcontrol.MaxKeyringBytes); err == nil && bytes.Equal(data, s.keyring()) {
			return true, nil
		}
		ring, err := loadKeyring(path)
		if err != nil {
			return false, err
		}
		for fingerprint, key := range s.keys {
			if public, there := ring[fingerprint]; !there || !bytes.Equal(public.Data, key.Data) {
				return false, nil
			}
		}
		return true, nil
	})
}

// loadKeyring reads the keyring at path by fingerprint. A missing one is
// empty, so the error of Load names the key that is not there.
func loadKeyring(path string) (map[string]pgpcontrol.Key, error) {
	data, _, err := sitefile.ReadText(path, "keyring", pgpcontrol.MaxKeyringBytes)
	if err != nil {
		return nil, err
	}
	keys, err := pgpcontrol.ParseKeyring(data)
	if err != nil {
		return nil, fmt.Errorf("%s cannot be read: %w", path, err)
	}
	ring := make(map[string]pgpcontrol.Key, len(keys))
	for _, key := range keys {
		if _, ok := ring[key.Fingerprint]; ok {
			return nil, fmt.Errorf("%s has key %s twice", path, key.Fingerprint)
		}
		ring[key.Fingerprint] = key
	}
	return ring, nil
}

// newKey gives public its settings, and checks the pattern.
func newKey(public pgpcontrol.Key, pattern string, enabled bool) (Key, error) {
	pattern, policy, err := compilePattern(pattern)
	if err != nil {
		return Key{}, err
	}
	return Key{Key: public, Pattern: pattern, Enabled: enabled, policy: policy}, nil
}

// CheckPattern checks the pattern of a key: gonn's group patterns, of which at
// least one selects groups. "*" is refused. The owner of the key could change
// every group with it, also those of other hierarchies and local ones.
func CheckPattern(pattern string) error {
	_, _, err := compilePattern(pattern)
	return err
}

// compilePattern returns the pattern as it is saved, without blanks, and its
// policy.
func compilePattern(pattern string) (string, groups.Policy, error) {
	terms := strings.Split(pattern, ",")
	for i, term := range terms {
		terms[i] = strings.TrimSpace(term)
		if strings.TrimPrefix(terms[i], "!") == "*" {
			return "", groups.Policy{}, errors.New(`the pattern "*" is for all groups, also your local ones; name the hierarchies of the key, such as de.*`)
		}
	}
	pattern = strings.Join(terms, ",")
	policy, err := groups.Compile(pattern)
	if err != nil {
		return "", groups.Policy{}, err
	}
	if policy.Wildmat() == "" {
		return "", groups.Policy{}, fmt.Errorf("the pattern %q selects no group; name the hierarchies of the key, such as de.*", pattern)
	}
	return pattern, policy, nil
}

// Offer is a key that somebody may import, as it is shown before.
type Offer struct {
	// Key is what the list would have after the import.
	Key Info `json:"key"`
	// Shown stands for exactly this key with these groups. Import compares it.
	Shown string `json:"shown"`
}

// Offer returns what Import would add. It refuses what Import refuses, and changes
// nothing.
func (s Set) Offer(public pgpcontrol.Key, pattern string) (Offer, error) {
	if old, ok := s.keys[public.Fingerprint]; ok {
		return Offer{}, AlreadyThere(old.info())
	}
	key, err := newKey(public, pattern, true)
	if err != nil {
		return Offer{}, err
	}
	return Offer{Key: key.info(), Shown: key.shown()}, nil
}

// shown is Offer.Shown: the fingerprint, and a hash of all that is saved of the key.
// The fingerprint alone is not enough. It does not cover the user IDs and subkeys,
// and somebody can make another key with the fingerprint of one in the format of
// PGP 2.
func (k Key) shown() string {
	hash := sha256.New()
	fmt.Fprintf(hash, "%s\n%s\n", k.Fingerprint, k.Pattern) // Neither has a line break.
	hash.Write(k.Data)
	return fmt.Sprintf("%s %x", k.Fingerprint, hash.Sum(nil))
}

// Import adds a key, switched on. A key that is there already is refused, and so is
// one that is not the Offer whose Shown is given. Without one, shown is empty.
func (s Set) Import(site string, public pgpcontrol.Key, pattern, shown string) (Set, Key, error) {
	if old, ok := s.keys[public.Fingerprint]; ok {
		return s, Key{}, AlreadyThere(old.info())
	}
	key, err := newKey(public, pattern, true)
	if err != nil {
		return s, Key{}, err
	}
	if shown != "" && shown != key.shown() {
		return s, Key{}, errors.New("this is not the key that was shown, or not with these groups; look at the key again")
	}
	next := s.with(key)
	if err := s.checkLoaded(site); err != nil {
		return s, Key{}, err
	}
	if err := next.saveKeyring(site); err != nil {
		return s, Key{}, err
	}
	if err := next.saveSettings(site); err != nil {
		return s, Key{}, err
	}
	return next, key, nil
}

// AlreadyThere is the refusal to import a key that the site has.
func AlreadyThere(key Info) error {
	return fmt.Errorf("the key is there already: %s; to replace it by a newer copy, remove it first, or run gonn group control key refresh", key)
}

// SetPattern changes the pattern of the key that name means (List.Find).
func (s Set) SetPattern(site, name, pattern string) (Set, Key, error) {
	return s.change(site, name, func(old Key) (Key, error) { return newKey(old.Key, pattern, old.Enabled) })
}

// SetEnabled switches the key that name means on or off.
func (s Set) SetEnabled(site, name string, enabled bool) (Set, Key, error) {
	return s.change(site, name, func(old Key) (Key, error) {
		old.Enabled = enabled
		return old, nil
	})
}

func (s Set) change(site, name string, change func(Key) (Key, error)) (Set, Key, error) {
	key, err := s.find(name)
	if err != nil {
		return s, Key{}, err
	}
	if key, err = change(key); err != nil {
		return s, Key{}, err
	}
	if err := s.checkLoaded(site); err != nil {
		return s, Key{}, err
	}
	next := s.with(key)
	if err := next.saveSettings(site); err != nil {
		return s, Key{}, err
	}
	return next, key, nil
}

// Remove removes the key that name means.
func (s Set) Remove(site, name string) (Set, Key, error) {
	key, err := s.find(name)
	if err != nil {
		return s, Key{}, err
	}
	if err := s.checkLoaded(site); err != nil {
		return s, Key{}, err
	}
	next := Set{keys: maps.Clone(s.keys)}
	delete(next.keys, key.Fingerprint)
	if err := next.saveSettings(site); err != nil {
		return s, Key{}, err
	}
	if err := next.saveKeyring(site); err != nil {
		return next, key, fmt.Errorf("the key has no settings any more and does not count, but it is still in the keyring: %w", err)
	}
	return next, key, nil
}

func (s Set) with(key Key) Set {
	next := Set{keys: map[string]Key{}}
	maps.Copy(next.keys, s.keys)
	next.keys[key.Fingerprint] = key
	return next
}

func (s Set) find(name string) (Key, error) {
	info, err := s.List().Find(name)
	return s.keys[info.Fingerprint], err
}

// sorted returns the keys in the order of their fingerprints.
func (s Set) sorted() []Key {
	return slices.SortedFunc(maps.Values(s.keys), func(a, b Key) int { return strings.Compare(a.Fingerprint, b.Fingerprint) })
}

// keyring is the contents of the file with the keys.
func (s Set) keyring() []byte {
	var ring []byte
	for _, key := range s.sorted() {
		ring = append(ring, key.Data...)
	}
	return ring
}

func (s Set) saveKeyring(site string) error {
	ring := s.keyring()
	// What cannot be read again must not be written.
	if len(ring) > pgpcontrol.MaxKeyringBytes {
		return fmt.Errorf("the keyring would be larger than %d MiB", pgpcontrol.MaxKeyringBytes>>20)
	}
	return sitefile.ReplaceFile(filepath.Join(site, KeyringFile), ring)
}

// saveSettings saves the patterns and states. It keeps the comments of the
// operator, and gives a new entry one with the names in the key.
func (s Set) saveSettings(site string) error {
	keys := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, key := range s.sorted() {
		var fingerprint, value yaml.Node
		fingerprint.SetString(key.Fingerprint)
		fingerprint.HeadComment = "# " + strings.Join(key.UserIDs, ", ")
		if err := value.Encode(entry{Pattern: key.Pattern, Enabled: &key.Enabled}); err != nil {
			return err
		}
		keys.Content = append(keys.Content, &fingerprint, &value)
	}
	name := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "keys"}
	return sitefile.UpdateYAML(filepath.Join(site, SettingsFile), &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{name, keys}})
}

// Info is what is shown of a key.
type Info struct {
	Fingerprint string `json:"fingerprint"`
	KeyID       string `json:"key_id"`
	Type        string `json:"type"`
	// Algorithm and Bits are the two parts of Type.
	Algorithm string `json:"algorithm"`
	Bits      int    `json:"bits"`
	// Weak is set for a key of fewer than strongBits. It counts all the same.
	Weak    bool      `json:"weak"`
	Created time.Time `json:"created"`
	UserIDs []string  `json:"user_ids"`
	Pattern string    `json:"pattern"`
	Enabled bool      `json:"enabled"`
	// Validity is "revoked" or "expired" (ListAt), else empty.
	// A revoked key does not count; an expired one does.
	Validity string `json:"validity,omitempty"`
}

// validity is Info.Validity of a key at the time now.
func (k Key) validity(now time.Time) string {
	switch {
	case k.Revoked:
		return "revoked"
	case !k.Expires.IsZero() && k.Expires.Before(now):
		return "expired"
	default:
		return ""
	}
}

func (k Key) info() Info {
	return Info{Fingerprint: k.Fingerprint, KeyID: k.ID, Type: k.Type, Algorithm: k.Algorithm, Bits: k.Bits, Weak: k.Bits < strongBits,
		Created: k.Created, UserIDs: k.UserIDs, Pattern: k.Pattern, Enabled: k.Enabled}
}

// String describes the key in one line.
func (k Key) String() string { return k.info().String() }

// String describes the key in one line.
func (i Info) String() string {
	return fmt.Sprintf("%s (%s) for %s, %s", i.Fingerprint, strings.Join(i.UserIDs, ", "), i.Pattern, i.state())
}

func (i Info) state() string {
	if i.Enabled {
		return "on"
	}
	return "off"
}

// List is the keys of a site as they are shown, in the order of their
// fingerprints.
type List struct {
	Keys []Info `json:"keys"`
}

// List returns the keys to show, without their validity, which changes with the time.
func (s Set) List() List {
	list := List{Keys: []Info{}}
	for _, key := range s.sorted() {
		list.Keys = append(list.Keys, key.info())
	}
	return list
}

// ListAt returns the keys to show, with their validity at the time now.
func (s Set) ListAt(now time.Time) List {
	list := s.List()
	for i, key := range s.sorted() {
		list.Keys[i].Validity = key.validity(now)
	}
	return list
}

// Text is the list with one key per line: fingerprint, on or off, pattern,
// type, date and user IDs, separated by tabs, and one field more for a key that
// is revoked or expired.
func (l List) Text() string {
	if len(l.Keys) == 0 {
		return "no keys; gonn group control key defaults installs those that come with gonn\n"
	}
	var out strings.Builder
	for _, key := range l.Keys {
		fmt.Fprintf(&out, "%s\t%s\t%s\t%s\t%s\t%s", key.Fingerprint, key.state(), key.Pattern, key.Type,
			key.Created.Format(time.DateOnly), strings.Join(key.UserIDs, ", "))
		if key.Validity != "" {
			out.WriteString("\t" + key.Validity)
		}
		out.WriteByte('\n')
	}
	return out.String()
}

// shortest is how many digits a short name of a key has at least. It is the
// length of the short key IDs that some hierarchies publish.
const shortest = 8

// Find returns the key that name means: its fingerprint, or at least eight
// digits from either end of it, or from the end of its key ID. Blanks, a
// leading 0x and small letters do not matter. A name that fits several keys is
// refused.
func (l List) Find(name string) (Info, error) {
	digits := strings.ToUpper(strings.Join(strings.Fields(name), ""))
	digits = strings.TrimPrefix(digits, "0X")
	if len(digits) < shortest || strings.Trim(digits, "0123456789ABCDEF") != "" {
		return Info{}, fmt.Errorf("%q names no key: want its fingerprint, or at least %d digits from the start or end of it", name, shortest)
	}
	var found []Info
	for _, key := range l.Keys {
		if key.Fingerprint == digits {
			return key, nil
		}
		if strings.HasPrefix(key.Fingerprint, digits) || strings.HasSuffix(key.Fingerprint, digits) || strings.HasSuffix(key.KeyID, digits) {
			found = append(found, key)
		}
	}
	switch len(found) {
	case 0:
		return Info{}, fmt.Errorf("no key %s; gonn group control key list shows the keys", digits)
	case 1:
		return found[0], nil
	}
	var names []string
	for _, key := range found {
		names = append(names, key.Fingerprint)
	}
	return Info{}, fmt.Errorf("%s fits several keys, give more digits: %s", digits, strings.Join(names, ", "))
}
