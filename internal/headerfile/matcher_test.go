package headerfile

import (
	"errors"
	"testing"
	"time"
)

// A Matcher says of each row what a search of a file with it finds.
func TestMatcherAgreesWithSearch(t *testing.T) {
	noon := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	row := Row{
		ID: 1, Arrived: noon, Posted: noon, MessageID: "<a@example.net>", Subject: "Fahrradhelm für  Kinder",
		Name: "Jürgen Example", Address: "juergen@example.net", Groups: []Group{{"local.talk", 1}},
	}
	file, err := Open(t.TempDir(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := file.Append(row); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		query Query
		want  bool
	}{
		{Query{Subject: []string{"HELM", "fur kinder"}}, true},
		{Query{Subject: []string{"helm", "rad", "bike"}}, false},
		{Query{Subject: []string{"jurgen"}}, false},
		{Query{Author: []string{"jurgen", "juergen@"}}, true},
		{Query{Author: []string{"example juergen"}}, false}, // The end of the name and the address.
		{Query{Subject: []string{"helm"}, Author: []string{"anna"}}, false},
		{Query{From: noon, To: noon.Add(time.Second)}, true},
		{Query{From: noon.Add(time.Second)}, false},
		{Query{To: noon}, false},
		{Query{To: time.Unix(0, 0)}, false},
	} {
		test.query.Limit = 1
		hits, err := file.Search(t.Context(), test.query)
		if err != nil {
			t.Fatal(err)
		}
		matches, err := test.query.Matcher()
		if err != nil {
			t.Fatal(err)
		}
		if got := matches(row); got != test.want || len(hits) == 1 != got {
			t.Errorf("%+v: the matcher says %v and the search finds %d; want %v", test.query, got, len(hits), test.want)
		}
	}
	if _, err := (Query{Author: []string{"\u0301"}}).Matcher(); !errors.Is(err, ErrEmptyWord) {
		t.Errorf("an empty word: %v", err)
	}
}
