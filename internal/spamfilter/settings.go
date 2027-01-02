package spamfilter

import (
	"fmt"

	"github.com/isotopp/gonn/internal/groups"
)

// Mode is what a check does with an article that it hits.
type Mode string

const (
	Off Mode = "off"
	// Report leaves the article alone and only reports the hit.
	Report Mode = "report"
	Drop   Mode = "drop"
)

// Check is the name of a check, which is also the key of its mode in the
// section spam of site.yaml.
type Check string

const (
	Crosspost Check = "crosspost"
	Binary    Check = "binary"
	Body      Check = "body"
	Sender    Check = "sender"
	Host      Check = "host"
)

// ByRule stands for the rules of the operator in a Hit. It is no check, and has no
// settings: each rule has its action.
const ByRule Check = "rule"

// Settings are the section spam of site.yaml.
type Settings struct {
	// ExemptModerated leaves out every article whose carried groups are all
	// moderated.
	ExemptModerated bool `yaml:"exempt-moderated"`
	Crosspost       Mode `yaml:"crosspost"`
	// CrosspostLimit is the largest number of groups without a hit.
	CrosspostLimit int  `yaml:"crosspost-limit"`
	Binary         Mode `yaml:"binary"`
	// BinaryGroups is a group pattern (groups.Compile). The groups that it
	// selects take binaries, as those with "binaries" in their name do.
	BinaryGroups string `yaml:"binary-groups,omitempty"`
	Body         Mode   `yaml:"body"`
	// The limits of body, sender and host are the largest counts without a hit.
	// BodyFollowupLimit is that of a follow-up.
	BodyLimit         int  `yaml:"body-limit"`
	BodyFollowupLimit int  `yaml:"body-followup-limit"`
	Sender            Mode `yaml:"sender"`
	SenderLimit       int  `yaml:"sender-limit"`
	Host              Mode `yaml:"host"`
	HostLimit         int  `yaml:"host-limit"`
}

// DefaultSettings are the settings of a site whose site.yaml has none.
func DefaultSettings() Settings {
	return Settings{
		ExemptModerated: true, Crosspost: Report, CrosspostLimit: 14, Binary: Report,
		Body: Report, BodyLimit: 5, BodyFollowupLimit: 10, Sender: Report, SenderLimit: 20, Host: Report, HostLimit: 20,
	}
}

// CheckMode checks the mode text of the setting name.
func CheckMode(name, text string) error {
	switch Mode(text) {
	case Off, Report, Drop:
		return nil
	}
	return fmt.Errorf("%s must be off, report or drop, not %q", name, text)
}

// CheckGroups checks the group pattern text of the setting name.
func CheckGroups(name, text string) error {
	if _, err := groups.Compile(text); err != nil {
		return fmt.Errorf("%s must be a group pattern: %w", name, err)
	}
	return nil
}

// Validate reports the first invalid setting.
func (s Settings) Validate() error {
	for _, check := range s.Checks() {
		if err := CheckMode("spam."+string(check.Check), string(check.Mode)); err != nil {
			return err
		}
		for _, limit := range check.Limits {
			if limit.Value <= 0 {
				return fmt.Errorf("%s must be positive", limit.Setting)
			}
		}
	}
	return CheckGroups("spam.binary-groups", s.BinaryGroups)
}

// CheckSettings are the mode and the limits of one check.
type CheckSettings struct {
	Check  Check   `json:"check"`
	Mode   Mode    `json:"mode"`
	Limits []Limit `json:"limits"`
}

// Limit is a limit that the operator can set, with its key in site.yaml.
type Limit struct {
	Setting string `json:"setting"`
	Value   int    `json:"value"`
}

// Checks lists all checks with their settings, in the order in which they run.
func (s Settings) Checks() []CheckSettings {
	return []CheckSettings{
		{Crosspost, s.Crosspost, []Limit{{"spam.crosspost-limit", s.CrosspostLimit}}},
		{Binary, s.Binary, []Limit{}},
		{Body, s.Body, []Limit{{"spam.body-limit", s.BodyLimit}, {"spam.body-followup-limit", s.BodyFollowupLimit}}},
		{Sender, s.Sender, []Limit{{"spam.sender-limit", s.SenderLimit}}},
		{Host, s.Host, []Limit{{"spam.host-limit", s.HostLimit}}},
	}
}
