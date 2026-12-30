package admission

import (
	"errors"

	"gonn/internal/groups"
)

// MaxTried is how many groups a PatternTrial names.
const MaxTried = 50

// PatternTrial is the reply of group.try, which has no command: what group patterns
// that somebody types would select. Problem says what is wrong with patterns that are
// not valid. Count is the number of carried groups that match, and Groups has the
// first MaxTried by name.
type PatternTrial struct {
	Valid   bool     `json:"valid"`
	Problem string   `json:"problem,omitempty"`
	Count   int      `json:"count"`
	Groups  []string `json:"groups"`
}

// TryPatterns tries group patterns on the carried groups. It changes nothing, and
// waits for no change of the groups.
func (a *Service) TryPatterns(args []string) (PatternTrial, error) {
	if len(args) != 1 {
		return PatternTrial{}, errors.New("expected group patterns")
	}
	policy, err := groups.Compile(args[0])
	if err != nil {
		return PatternTrial{Problem: err.Error(), Groups: []string{}}, nil
	}
	names, count := a.carried.Load().Matching(policy, MaxTried)
	return PatternTrial{Valid: true, Count: count, Groups: names}, nil
}
