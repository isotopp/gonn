package site

import (
	"fmt"
	"strings"

	"gonn/internal/sitefile"
)

const (
	defaultGPG = "gpg1"
	gpgOff     = "off"
)

// Program returns the GnuPG 1.4 that checks the signatures of control
// messages, or "" if that is switched off. A name without a slash is looked up
// in PATH, and a relative path counts from the site directory.
func (c ControlSettings) Program(site string) string {
	switch name := string(c.GPG); {
	case name == "":
		return defaultGPG
	case name == gpgOff:
		return ""
	case strings.Contains(name, "/"):
		return sitefile.Path(site, name)
	default:
		return name
	}
}

// checkGPG refuses an empty value, which would leave open whether it means the
// default or off. Whether the program is there is not checked: gonn runs
// without it.
func checkGPG(name, text string) error {
	if strings.TrimSpace(text) != text || text == "" || strings.ContainsFunc(text, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return fmt.Errorf("%s must be the name or path of GnuPG 1.4, such as %s, or %s, not %q", name, defaultGPG, gpgOff, text)
	}
	return nil
}
