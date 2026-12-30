package controlkeys

import (
	"embed"
	"fmt"

	"gonn/internal/pgpcontrol"
)

//go:embed keys/*.asc
var keyFiles embed.FS

// defaults are the keys that a new site has. The patterns are those in the
// control.ctl of INN, which excludes nothing for either.
var defaults = []struct{ file, pattern string }{
	{"keys/big8.asc", "comp.*,humanities.*,misc.*,news.*,rec.*,sci.*,soc.*,talk.*"},
	{"keys/de.asc", "de.*"},
}

// Default says what InstallDefaults did with one of the default keys.
type Default struct {
	Key
	// Installed is false if the site had the key already. Its pattern and
	// state are then as they were.
	Installed bool
}

// InstallDefaults adds the keys of the Big 8 and of de.*, switched on, unless
// they are there. It changes no key of the site.
func (s Set) InstallDefaults(site string) (Set, []Default, error) {
	next := s
	var done []Default
	for _, d := range defaults {
		data, err := keyFiles.ReadFile(d.file)
		if err != nil {
			return s, nil, err
		}
		public, err := pgpcontrol.ParseKeyFile(data)
		if err != nil {
			return s, nil, fmt.Errorf("%s: %w", d.file, err)
		}
		key, there := s.keys[public.Fingerprint]
		if !there {
			if key, err = newKey(public, d.pattern, true); err != nil {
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
