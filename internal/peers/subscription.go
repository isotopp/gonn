package peers

import (
	"fmt"

	"github.com/isotopp/gonn/internal/groups"
)

// Subscription holds the sources seen by the daemon and the effective policy
// available to routing. Recovery can load these from different complete files.
type Subscription struct {
	Allowed   string
	Requested string
	Effective EffectiveSubscription
}

// EffectiveSubscription matches groups selected by both policies. Its zero
// value selects no groups.
type EffectiveSubscription struct {
	allowed, requested                 groups.Policy
	allowedPatterns, requestedPatterns string
}

// CompileEffectiveSubscription compiles independently ranked policies so that
// each candidate group must satisfy the allowed and requested selections.
func CompileEffectiveSubscription(allowed, requested string) (EffectiveSubscription, error) {
	allowedPolicy, err := groups.Compile(allowed)
	if err != nil {
		return EffectiveSubscription{}, fmt.Errorf("allowed groups: %w", err)
	}
	requestedPolicy, err := groups.Compile(requested)
	if err != nil {
		return EffectiveSubscription{}, fmt.Errorf("requested groups: %w", err)
	}
	return EffectiveSubscription{
		allowed: allowedPolicy, requested: requestedPolicy,
		allowedPatterns: allowed, requestedPatterns: requested,
	}, nil
}

// Patterns returns the source expressions captured in this effective version.
func (p EffectiveSubscription) Patterns() (allowed, requested string) {
	return p.allowedPatterns, p.requestedPatterns
}

// Match reports whether both policies select the group.
func (p EffectiveSubscription) Match(name string) bool {
	return p.allowed.Match(name) && p.requested.Match(name)
}

// MatchAny reports whether one or more groups of a crosspost are effective.
func (p EffectiveSubscription) MatchAny(names []string) bool {
	for _, name := range names {
		if p.Match(name) {
			return true
		}
	}
	return false
}

// Subscription returns the active subscription without its peer's credentials.
func (r Registry) Subscription(name string) (Subscription, bool) {
	peer, found := r.peers[name]
	return peer.Subscription, found
}
