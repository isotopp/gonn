// Package sitefile holds the helpers every layer uses for files in a site
// directory: resolving names against the site, replacing files atomically,
// and parsing and formatting the sizes and times those files contain.
package sitefile

import "path/filepath"

// Path resolves name against the site directory. An absolute name is
// returned unchanged.
func Path(site, name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(site, name)
}
