package readerapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/userdb"
)

const (
	// postIdentitySetting is the user's setting with the name and address
	// of posts. It is the only one gonn uses itself.
	postIdentitySetting = "post-identity"
	// maxPostName is the longest name of a post identity, in characters.
	maxPostName = 128
	// maxPostAddress and maxLocalPart are the limits of RFC 5321 for an
	// address and for the part before its @.
	maxPostAddress = 254
	maxLocalPart   = 64
)

// postAddress matches a plain address: a dot-atom of RFC 5322, and a domain
// as in the DNS. Quoted local parts and address literals are left out, since
// nobody posts with them and other readers trip over them. The newsreader has
// the same rule in web/readers/src/logic/write.ts; testdata/rules/addresses.json
// is for both.
var postAddress = regexp.MustCompile("^[a-zA-Z0-9!#$%&'*+/=?^_`{|}~-]+(\\.[a-zA-Z0-9!#$%&'*+/=?^_`{|}~-]+)*" +
	`@[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$`)

var errSettingsTooLarge = &apiError{code: codeTooLarge,
	text: "The settings would be larger than 64 KiB."}

// postIdentity is the name and address a user posts with.
type postIdentity struct {
	// Name may be empty.
	Name    string `json:"name"`
	Address string `json:"address"`
}

// check refuses an identity that could not stand in a From header.
func (p postIdentity) check() error {
	if utf8.RuneCountInString(p.Name) > maxPostName {
		return badRequest("The name in post-identity has more than 128 characters.")
	}
	if strings.ContainsFunc(p.Name, func(r rune) bool {
		return unicode.In(r, unicode.Cc, unicode.Zl, unicode.Zp)
	}) {
		return badRequest("The name in post-identity has a line break or a control character.")
	}
	if len(p.Address) > maxPostAddress || strings.IndexByte(p.Address, '@') > maxLocalPart || !postAddress.MatchString(p.Address) {
		return badRequest("The address in post-identity must be a plain one, such as alice@example.net. " +
			"A dot cannot be first, last or next to another, and no part after the @ begins or ends with a hyphen.")
	}
	return nil
}

// userSettings are settings by name. gonn looks into none but
// postIdentitySetting.
type userSettings map[string]json.RawMessage

func (s *service) getSettings(c *call, _ none) (userSettings, error) {
	return c.DB.Settings(c.Context())
}

// putSettings changes the settings that are named and keeps the others, so
// that an app does not delete what another version of it has stored.
func (s *service) putSettings(c *call, in userSettings) (nothing, error) {
	if value, ok := in[postIdentitySetting]; ok {
		checked, err := checkPostIdentity(value)
		if err != nil {
			return nothing{}, err
		}
		in[postIdentitySetting] = checked
	}
	err := c.DB.ChangeSettings(c.Context(), in)
	if errors.Is(err, userdb.ErrSettingsTooLarge) {
		return nothing{}, errSettingsTooLarge
	}
	return nothing{}, err
}

// checkPostIdentity returns the value to store for a post identity: null, or
// a valid identity written by gonn, so that every reader of it sees what was
// checked here.
func checkPostIdentity(value json.RawMessage) (json.RawMessage, error) {
	var identity *postIdentity
	decoder := json.NewDecoder(bytes.NewReader(value))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&identity); err != nil {
		return nil, badRequest(`post-identity must be {"name": "…", "address": "…"}.`)
	}
	if identity == nil {
		return nil, nil
	}
	if err := identity.check(); err != nil {
		return nil, err
	}
	return json.Marshal(identity)
}
