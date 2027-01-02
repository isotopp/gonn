package spamhits

import "github.com/isotopp/gonn/internal/spamfilter"

// Above says how many of the remembered hits of a limit are above another value of it.
//
// The list keeps the latest hits of a flood, and only the number of those before them.
// They are counted here too, so a flood counts with all its articles.
type Above struct {
	// Hits is how many hits of the limit there were.
	Hits int64
	// Above is how many of them are above the value for sure, and Unsure how many more
	// may be, or may belong to the other limit of the check.
	Above, Unsure int64
	// HigherLimit is set if some of the hits come from a time when the limit was above
	// the value. Nothing is known then about what was between the two.
	HigherLimit bool
}

// CountAbove counts the hits of a check above value. all is from List.Latest. limit is
// the present limit, and other the present one for the other articles that the check
// looks at (body has one for follow-ups), or 0 if there is none.
//
// A hit does not say which of two limits it was above, only its number. So a hit with
// neither number, from before a change, is unsure. If both are the same, all hits count.
func CountAbove(all []Hit, check spamfilter.Check, limit, other, value int) (sum Above) {
	if other == limit {
		other = 0
	}
	// What the hits with one key are, among those seen so far.
	type kinds struct{ ours, others, unclear bool }
	seen := map[key]*kinds{}
	for _, hit := range all {
		if hit.Check != string(check) {
			continue
		}
		k := keyOf(hit.SpamHit)
		kind := seen[k]
		if kind == nil {
			kind = new(kinds)
			seen[k] = kind
		}
		switch {
		case other == 0 || hit.Limit == limit:
			kind.ours = true
			sum.Hits++
			if hit.Count > value {
				sum.Above++
			}
			sum.HigherLimit = sum.HigherLimit || hit.Limit > value
		case hit.Limit == other:
			kind.others = true
		default:
			kind.unclear = true
			if hit.Count > value {
				sum.Unsure++
			}
		}
		if hit.Earlier == 0 {
			continue
		}
		// The latest first, so all others with this key were seen.
		switch {
		case kind.ours && !kind.others && !kind.unclear:
			above, unsure := earlierAbove(hit, value)
			sum.Hits += hit.Earlier
			sum.Above += above
			sum.Unsure += unsure
		case kind.ours || kind.unclear:
			sum.Unsure += hit.Earlier
		}
	}
	return sum
}

// earlierAbove says how many of the hits before the oldest one in the list were above
// value, and how many more may have been. The limit of the oldest one says nothing about
// them: they can be from a time with a lower one.
func earlierAbove(oldest Hit, value int) (above, unsure int64) {
	if oldest.Key == "" {
		return 0, oldest.Earlier // Each has a number of its own, such as that of its groups.
	}
	// The count rises by one with each article. What the count of the oldest hit does not
	// explain was a flood before this one.
	flood := min(oldest.Earlier, max(0, int64(oldest.Count-1-oldest.Limit)))
	return min(flood, max(0, int64(oldest.Count-1-value))), oldest.Earlier - flood
}
