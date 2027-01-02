package spamstats

import (
	"cmp"
	"slices"

	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamhits"
)

// Rows puts the hits of each flood together, for a list that people read. hits are the
// latest first, as spamhits.List.Latest returns them, and so are the rows, by their
// latest hit, and the hits in each. A hit that is in no flood is a row of its own.
//
// As in the log, a flood of body, sender or host is what has the same key without a
// quiet time in between. All others need more than plainLimit hits within plainQuiet.
// Unlike there, those of each rule are apart, since each is judged by itself.
func Rows(hits []spamhits.Hit) [][]spamhits.Hit {
	type kind struct {
		floodID
		rule string
	}
	// run has the places of its hits.
	type run struct{ places []int }
	var runs []*run
	latest := map[kind]*run{}
	for i, hit := range hits {
		of := kind{floodID{check: spamfilter.Check(hit.Check), key: hit.Key}, hit.Rule}
		quiet := of.check.Quiet()
		if hit.Key == "" {
			of.source, quiet = spamhits.Source{Peer: hit.Peer, Account: hit.Account}, plainQuiet
		}
		one := latest[of]
		if one == nil || hits[one.places[len(one.places)-1]].At.Sub(hit.At) > quiet {
			one = new(run)
			latest[of] = one
			runs = append(runs, one)
		}
		one.places = append(one.places, i)
	}
	var places [][]int
	for _, one := range runs {
		if hits[one.places[0]].Key != "" || isFlood(hits, one.places) {
			places = append(places, one.places)
			continue
		}
		for _, place := range one.places {
			places = append(places, []int{place})
		}
	}
	slices.SortFunc(places, func(a, b []int) int { return cmp.Compare(a[0], b[0]) })
	rows := make([][]spamhits.Hit, len(places))
	for i, row := range places {
		rows[i] = make([]spamhits.Hit, len(row))
		for at, place := range row {
			rows[i][at] = hits[place]
		}
	}
	return rows
}

// isFlood reports whether there are more than plainLimit hits within plainQuiet.
func isFlood(hits []spamhits.Hit, places []int) bool {
	for i := plainLimit; i < len(places); i++ {
		if hits[places[i-plainLimit]].At.Sub(hits[places[i]].At) <= plainQuiet {
			return true
		}
	}
	return false
}
