package controlkeys

import (
	"testing"

	"github.com/isotopp/gonn/internal/pgpcontrol"
)

// Each verdict has one state. The words are those of pgpcontrol, and only a
// genuine message is called good.
func TestStates(t *testing.T) {
	for _, test := range []struct {
		verdict Verdict
		want    State
		label   string
		rank    int
	}{
		{Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.Good}, Key: Key{Enabled: true}, Covers: true}, GoodSignature, "good_signature", 3},
		{Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.Good}, Covers: true}, KeySwitchedOff, "key_switched_off", 2},
		{Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.Good}}, KeySwitchedOff, "key_switched_off", 2},
		{Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.Good}, Key: Key{Enabled: true}}, WrongHierarchy, "wrong_hierarchy", 2},
		{Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.UnknownKey}}, UnknownKey, "unknown_key", 1},
		{Verdict{}, CannotBeChecked, "cannot_be_checked", 1},
		{Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.Unsigned}}, Unsigned, "unsigned", 0},
		{Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.Bad}}, BadSignature, "bad_signature", 0},
	} {
		got := test.verdict.State()
		if got != test.want || got.Label() != test.label || got.Rank() != test.rank {
			t.Errorf("%+v: state %q, label %q, rank %d", test.verdict, got, got.Label(), got.Rank())
		}
		if (got == GoodSignature) != test.verdict.Genuine() {
			t.Errorf("%q, but genuine %v", got, test.verdict.Genuine())
		}
		if test.verdict.Outcome != pgpcontrol.Good && got.String() != test.verdict.Outcome.String() {
			t.Errorf("state %q, outcome %q", got, test.verdict.Outcome)
		}
	}
	if State("").String() != "not checked" || State("").Rank() != 0 {
		t.Error("the zero State is not that of an unchecked message")
	}
}
