package metrichistory

import (
	"math"
	"slices"
	"strconv"
	"time"
)

// Values are those of a series on a Grid. They have NaN where there is no value, which
// JSON has as null. They are empty if there is none at all.
type Values []float64

// MarshalJSON writes six digits of each value, which is more than a chart can show, and
// a third of the size of all of them.
func (v Values) MarshalJSON() ([]byte, error) {
	out := append(make([]byte, 0, 8*len(v)+2), '[')
	for i, value := range v {
		if i > 0 {
			out = append(out, ',')
		}
		if math.IsNaN(value) {
			out = append(out, "null"...)
		} else {
			out = strconv.AppendFloat(out, value, 'g', 6, 64)
		}
	}
	return append(out, ']'), nil
}

// Grid has the lines of an Answer on common times, so that a missing value can be seen.
type Grid struct {
	// From is the time that the first values stand for, and To the end of the range, in
	// Unix seconds. Value i stands for the time from From + i·Step on, a step long.
	From, To, Step int64
	// Values has those of each line, in the same order.
	Values []Values
}

// OnGrid puts the values of the answer to a query from from to to in their places.
func (a Answer) OnGrid(from, to time.Time) Grid {
	step := int64(a.Step / time.Second)
	first := from.Unix() / step
	count := to.Unix()/step - first + 1
	grid := Grid{From: first * step, To: to.Unix(), Step: step, Values: make([]Values, len(a.Lines))}
	for i, line := range a.Lines {
		if len(line.Points) == 0 {
			continue
		}
		found := slices.Repeat(Values{math.NaN()}, int(count))
		for _, point := range line.Points {
			if at := point.Time.Unix()/step - first; at >= 0 && at < count {
				found[at] = point.Value
			}
		}
		grid.Values[i] = found
	}
	return grid
}
