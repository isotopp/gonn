package metrichistory

import (
	"context"
	"database/sql"
	"time"
)

// Query asks for the values of some series.
type Query struct {
	// Series are the names, as in Series.Name.
	Series []string
	// From and To are the range. The points that they lie in belong to it.
	From, To time.Time
	// Step is the time that a point stands for. It is made longer to full minutes,
	// and to full hours if the range begins more than 48 hours ago.
	Step time.Duration
}

// Answer is what History.Read returns.
type Answer struct {
	// Step is the time that each point stands for.
	Step time.Duration
	// Lines has one line for each name in the query, in the same order.
	Lines []Line
}

// Line is a series with its values. That of a name without values in the file has
// neither Kind nor Points.
type Line struct {
	Series
	Points []Point
}

// Point is a value for the time from Time until a step later. A time without a
// value has no point, so a chart must show a gap where the next point is more than
// a step away.
type Point struct {
	Time  time.Time
	Value float64
}

// oldMinutes is how much older than minutesKept the beginning of a range may be and
// still gets minutes, since the clock goes on between a question and its answer.
const oldMinutes = 5

// Read returns the values of the series in a range of time. Values that share a
// step are put together as Kind says. It returns ErrUnavailable while there is no
// history.
//
// It does not know who asks: it returns the series of any peer that is named. Line.Peer
// says whose they are.
func (h *History) Read(ctx context.Context, q Query) (Answer, error) {
	unit, table := time.Minute, "minutes"
	step := roundUp(q.Step, time.Minute)
	oldest := h.options.Now().Unix()/60 - minutesKept - oldMinutes
	if step%time.Hour == 0 || q.From.Unix()/60 < oldest {
		unit, table = time.Hour, "hours"
		step = roundUp(step, time.Hour)
	}
	seconds, stepUnits := int64(unit/time.Second), int64(step/unit)
	first := q.From.Unix() / seconds
	first -= first % stepUnits

	answer := Answer{Step: step, Lines: make([]Line, len(q.Series))}
	err := h.reading(func(db *sql.DB) error {
		// The lines by the ID of their series. A name may be there twice.
		lines := map[int64][]*Line{}
		for i, name := range q.Series {
			line := &answer.Lines[i]
			line.Name = name
			var id int64
			err := db.QueryRowContext(ctx, "SELECT id, kind, peer FROM series WHERE name = ?", name).Scan(&id, &line.Kind, &line.Peer)
			if err == sql.ErrNoRows {
				continue
			}
			if err != nil {
				return err
			}
			lines[id] = append(lines[id], line)
		}
		if len(lines) == 0 {
			return nil
		}
		folds := map[int64]*fold{}
		point := first
		finish := func() {
			for id, f := range folds {
				for _, line := range lines[id] {
					line.Points = append(line.Points, Point{Time: time.Unix(point*seconds, 0).UTC(), Value: f.of(line.Kind)})
				}
			}
			clear(folds)
		}
		err := each(ctx, db, table, first, q.To.Unix()/seconds, func(at int64, n number) {
			if at -= at % stepUnits; at != point {
				finish()
				point = at
			}
			if lines[n.series] == nil {
				return
			}
			f := folds[n.series]
			if f == nil {
				f = &fold{}
				folds[n.series] = f
			}
			f.add(n.value)
		})
		finish()
		return err
	})
	if err != nil {
		return Answer{}, err
	}
	return answer, nil
}

// Series returns all series of the last 90 days, sorted by name.
func (h *History) Series(ctx context.Context) ([]Series, error) {
	var all []Series
	err := h.reading(func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, "SELECT name, kind, peer FROM series ORDER BY name")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var s Series
			if err := rows.Scan(&s.Name, &s.Kind, &s.Peer); err != nil {
				return err
			}
			all = append(all, s)
		}
		return rows.Err()
	})
	return all, err
}

// reading calls do with the open file. It notes damage that do finds, for the next
// sample to set the file aside.
func (h *History) reading(do func(*sql.DB) error) error {
	h.files.RLock()
	db := h.db
	if db == nil {
		h.files.RUnlock()
		return ErrUnavailable
	}
	err := do(db)
	h.files.RUnlock()
	if err != nil && damaged(err) {
		h.files.Lock()
		if h.db == db {
			h.spoiled = err
		}
		h.files.Unlock()
	}
	return err
}

// roundUp makes d at least one unit, and a multiple of it.
func roundUp(d, unit time.Duration) time.Duration {
	return max((d+unit-1)/unit, 1) * unit
}
