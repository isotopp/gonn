package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/spamhits"
)

// spamSettings are the settings of the spam filter, each by its key in site.yaml, such as
// spam.body-limit. The values are texts, as gonn config set takes them.
type spamSettings struct {
	// Values are those in use.
	Values   map[string]string `json:"values"`
	Defaults map[string]string `json:"defaults"`
	// SetBy has the flag or the variable of each setting that has one. It beats
	// site.yaml, so a change does nothing.
	SetBy map[string]string `json:"set_by"`
	// WithoutCopies is null unless gonn drops articles and has no place for the copies.
	WithoutCopies *uncopiedDrop `json:"without_copies"`
}

// spamKeys begins the keys of the settings of the spam filter.
const spamKeys = "spam."

func (s *daemon) spamSettings(args []string) (spamSettings, error) {
	if len(args) != 0 {
		return spamSettings{}, errors.New("settings takes no arguments")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	settings := spamSettings{Values: map[string]string{}, Defaults: map[string]string{}, SetBy: map[string]string{}, WithoutCopies: s.dropsWithoutCopies()}
	for _, origin := range site.SiteSources(s.cfg, s.keys, s.flags, s.env) {
		if strings.HasPrefix(origin.Key, spamKeys) {
			settings.Values[origin.Key] = origin.Value
			if by := site.Override(origin.Key, s.flags, s.env); by != "" {
				settings.SetBy[origin.Key] = by
			}
		}
	}
	for _, setting := range site.Settings() {
		if strings.HasPrefix(setting.Key, spamKeys) {
			settings.Defaults[setting.Key] = setting.Default
		}
	}
	return settings, nil
}

// spamLimitTrial says what another value of a limit would have meant for the hits that
// gonn remembers. See spamhits.Above.
type spamLimitTrial struct {
	Setting string `json:"setting"`
	Value   int    `json:"value"`
	// Limit is the present value.
	Limit       int   `json:"limit"`
	Hits        int64 `json:"hits"`
	Above       int64 `json:"above"`
	Unsure      int64 `json:"unsure"`
	HigherLimit bool  `json:"higher_limit"`
}

// trySpamLimit takes the setting of a limit and a value for it.
func (s *daemon) trySpamLimit(args []string) (spamLimitTrial, error) {
	if len(args) != 2 {
		return spamLimitTrial{}, errors.New("expected the setting of a limit and a value")
	}
	value, err := strconv.Atoi(args[1])
	if err != nil || value <= 0 {
		return spamLimitTrial{}, fmt.Errorf("%s must be positive", args[0])
	}
	s.mu.Lock()
	settings := s.cfg.Spam
	s.mu.Unlock()
	for _, check := range settings.Checks() {
		for i, limit := range check.Limits {
			if limit.Setting != args[0] {
				continue
			}
			other := 0
			if len(check.Limits) == 2 {
				other = check.Limits[1-i].Value
			}
			above := spamhits.CountAbove(s.spamHits.Latest(time.Now()), check.Check, limit.Value, other, value)
			return spamLimitTrial{Setting: limit.Setting, Value: value, Limit: limit.Value,
				Hits: above.Hits, Above: above.Above, Unsure: above.Unsure, HigherLimit: above.HigherLimit}, nil
		}
	}
	return spamLimitTrial{}, fmt.Errorf("%q is not a limit of the spam filter", args[0])
}
