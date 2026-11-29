package groups_test

import (
	"testing"

	"gonn/internal/groups"
)

func TestSubscriptionPolicy(t *testing.T) {
	tests := []struct {
		name, expression string
		crosspost        []string
		want             bool
	}{
		{"empty defaults to none", "", []string{"comp.test"}, false},
		{"crosspost matches another comp group", "comp.*,kiel.*,!comp.test", []string{"comp.test", "comp.lang.go"}, true},
		{"crosspost matches a kiel group", "comp.*,kiel.*,!comp.test", []string{"kiel.example", "comp.test"}, true},
		{"excluded group alone", "comp.*,kiel.*,!comp.test", []string{"comp.test"}, false},
		{"component prefix boundaries", "comp.*", []string{"comp", "compaq.test"}, false},
		{"specific inclusion restores Ruby", "comp.*,!comp.lang.*,comp.lang.ruby", []string{"comp.lang.ruby"}, true},
		{"other language groups remain excluded", "comp.*,!comp.lang.*,comp.lang.ruby", []string{"comp.lang.go"}, false},
		{"equal denial wins in forward order", "comp.*,!comp.*", []string{"comp.lang.go"}, false},
		{"equal denial wins in reverse order", "!comp.*,comp.*", []string{"comp.lang.go"}, false},
		{"local admin matches like other groups", "*,!local.*,local.admin", []string{"local.admin"}, true},
		{"other local groups remain excluded", "*,!local.*,local.admin", []string{"local.misc"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			policy := compile(t, tt.expression)
			if got := policy.MatchAny(tt.crosspost); got != tt.want {
				t.Fatalf("policy %q for groups %v = %t, want %t", tt.expression, tt.crosspost, got, tt.want)
			}
		})
	}
}

func TestFirstMatchingStorageRule(t *testing.T) {
	rules := []groups.StorageRule{
		{Groups: compile(t, "kiel.*"), Destination: "kiel"},
		{Groups: compile(t, "comp.lang.go"), Destination: "go"},
		{Groups: compile(t, "*"), Destination: "default"},
	}
	if got, ok := groups.SelectStorageDestination(rules, []string{"comp.lang.go", "kiel.example"}); !ok || got != "kiel" {
		t.Fatalf("expected first matching storage rule for the whole crosspost, got %q, %t", got, ok)
	}
	if got, ok := groups.SelectStorageDestination(rules, []string{"local.admin"}); !ok || got != "default" {
		t.Fatalf("expected explicit catch-all for local.admin, got %q, %t", got, ok)
	}
}

func compile(t *testing.T, expression string) groups.Policy {
	t.Helper()
	policy, err := groups.Compile(expression)
	if err != nil {
		t.Fatal(err)
	}
	return policy
}
