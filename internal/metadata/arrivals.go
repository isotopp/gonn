package metadata

import (
	"context"
	"database/sql"
	"math"
	"time"

	"gonn/internal/spool"
)

// arrivalMargin is how much earlier than the asked time the walk of
// ArrivalsSince goes on. History is in filing order, and an article is
// filed some time after it arrived: the write to its buffer can be slow,
// and an article that arrived later can overtake it. So an article that
// arrived before the asked time can have one below it that arrived after
// it, but only if it took longer to file than the two arrivals are apart.
// Ten minutes is far more than a filing takes, also on a stalled disk, and
// covers a small step of the clock. A larger step back hides the articles
// filed just before it.
const arrivalMargin = 10 * time.Minute

// Arrival is an article that can still be retrieved as far as the metadata
// tells, with the groups it is filed in, in Newsgroups order. The spool
// may have overwritten its record since.
type Arrival struct {
	MessageID string
	Token     spool.Token
	Groups    []string
}

// The outer joins keep the rows without a fitting article: the walk needs
// their IDs and arrival times.
const arrivalsSQL = `
SELECT h.id, h.message_id, h.recent, a.token_buffer, a.token_position, a.token_length, g.name
FROM (
	SELECT id, message_id, (arrived_at, arrived_ns) >= (?, ?) AS wanted, arrived_at >= ? AS recent
	FROM history WHERE id < ? ORDER BY id DESC LIMIT ?
) AS h
LEFT JOIN articles AS a ON h.wanted AND a.history_id = h.id AND a.unavailable = 0
LEFT JOIN article_groups AS g ON g.history_id = a.history_id AND g.article_number IS NOT NULL
ORDER BY h.id DESC, g.ordinal`

// ArrivalsSince returns one page of the articles that arrived at or after
// since, newest filing first. It reads up to limit rows of history below
// the ID before, or the newest rows if before is 0, and returns the before
// of the next page, or 0 after the last one. So a page can be empty
// although more follow.
//
// It walks history because there is no index on the arrival time, which
// every filing would pay for. The walk ends at a page without a row that
// arrived after since less arrivalMargin. Each call is one query, so no
// read transaction is open between pages. An article filed during the walk
// is not part of it.
func (s *Store) ArrivalsSince(ctx context.Context, since time.Time, before int64, limit int) (arrivals []Arrival, next int64, err error) {
	if before == 0 {
		before = math.MaxInt64
	}
	rows, err := s.db.QueryContext(ctx, arrivalsSQL,
		since.Unix(), since.Nanosecond(), since.Add(-arrivalMargin).Unix(), before, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	read, anyRecent := 0, false
	last, listed := int64(0), int64(0)
	for rows.Next() {
		var id int64
		var messageID string
		var recent bool
		var bufferID []byte
		var position, length sql.NullInt64
		var group sql.NullString
		if err := rows.Scan(&id, &messageID, &recent, &bufferID, &position, &length, &group); err != nil {
			return nil, 0, err
		}
		if id != last {
			read++
			last = id
			anyRecent = anyRecent || recent
		}
		if !group.Valid {
			continue
		}
		if listed != id {
			token, err := decodeToken(bufferID, position.Int64, length.Int64)
			if err != nil {
				return nil, 0, err
			}
			arrivals = append(arrivals, Arrival{MessageID: messageID, Token: token})
			listed = id
		}
		arrival := &arrivals[len(arrivals)-1]
		arrival.Groups = append(arrival.Groups, group.String)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if read == limit && anyRecent {
		next = last
	}
	return arrivals, next, nil
}
