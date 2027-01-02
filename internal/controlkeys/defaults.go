package controlkeys

import (
	"embed"
	"fmt"
	"path"

	"github.com/isotopp/gonn/internal/keysource"
	"github.com/isotopp/gonn/internal/pgpcontrol"
)

//go:embed keys/*.asc
var keyFiles embed.FS

// Embedded returns the copy of a key that comes with gonn. It refuses one that is
// not the key in keysource.
func Embedded(key keysource.Key) (pgpcontrol.Key, error) {
	name := path.Join("keys", key.File)
	data, err := keyFiles.ReadFile(name)
	if err != nil {
		return pgpcontrol.Key{}, err
	}
	public, err := pgpcontrol.ParseKeyFile(data)
	if err != nil {
		return pgpcontrol.Key{}, fmt.Errorf("%s: %w", name, err)
	}
	if !key.Is(public) {
		return pgpcontrol.Key{}, fmt.Errorf("%s has key %s, %s; it must be %s, %s %d", name, public.Fingerprint, public.Type, key.Fingerprint, key.Algorithm, key.Bits)
	}
	return public, nil
}

// Default says what InstallDefaults did with one of the default keys.
type Default struct {
	Key
	// Installed is false if the site had the key already. Its pattern and
	// state are then as they were.
	Installed bool
}

// InstallDefaults adds the keys that come with gonn unless they are there: those
// of the Big 8 and of de.* switched on, the others off. It changes no key of the
// site.
func (s Set) InstallDefaults(site string) (Set, []Default, error) {
	next := s
	var done []Default
	for _, d := range keysource.Keys() {
		public, err := Embedded(d)
		if err != nil {
			return s, nil, err
		}
		key, there := s.keys[public.Fingerprint]
		if !there {
			if key, err = newKey(public, d.Pattern, d.On); err != nil {
				return s, nil, err
			}
			next = next.with(key)
		}
		done = append(done, Default{Key: key, Installed: !there})
	}
	if len(next.keys) == len(s.keys) {
		return s, done, nil
	}
	if err := s.checkLoaded(site); err != nil {
		return s, nil, err
	}
	if err := next.saveKeyring(site); err != nil {
		return s, nil, err
	}
	if err := next.saveSettings(site); err != nil {
		return s, nil, err
	}
	return next, done, nil
}
