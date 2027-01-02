package peers_test

import (
	"testing"

	"github.com/isotopp/gonn/internal/peers"
)

func TestCrosspostNeedsOneGroupSelectedByBothPolicies(t *testing.T) {
	policy, err := peers.CompileEffectiveSubscription("comp.*,!comp.test", "comp.test,kiel.*,comp.lang.ruby")
	if err != nil {
		t.Fatal(err)
	}
	if policy.MatchAny([]string{"comp.lang.go", "comp.test", "kiel.local"}) {
		t.Fatal("selected a crosspost without one group allowed and requested")
	}
	if !policy.MatchAny([]string{"kiel.local", "comp.lang.ruby"}) {
		t.Fatal("missed the group both policies selected")
	}
}
