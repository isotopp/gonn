package metadata

import (
	"context"
	"database/sql"
	"errors"
)

// metabufStateMigration adds one row per metabuf. member and turn_end record
// the current member and the write position at which its turn ends. horizon
// is the ring horizon, kept by the wrap sweep and expiry.
const metabufStateMigration = `
CREATE TABLE metabuf_state (
	metabuf  TEXT PRIMARY KEY COLLATE BINARY,
	member   TEXT NOT NULL COLLATE BINARY,
	turn_end INTEGER NOT NULL,
	horizon  INTEGER NOT NULL DEFAULT 0
) WITHOUT ROWID;
`

// MetabufTurn names a metabuf's current member and the member write
// position at which its turn ends.
type MetabufTurn struct {
	Member string
	End    int64
}

// MetabufTurn returns the recorded turn of a metabuf. found is false when no
// turn has been recorded.
func (s *Store) MetabufTurn(ctx context.Context, metabuf string) (turn MetabufTurn, found bool, err error) {
	err = s.statements.QueryRowContext(ctx,
		"SELECT member, turn_end FROM metabuf_state WHERE metabuf = ?", metabuf).Scan(&turn.Member, &turn.End)
	if errors.Is(err, sql.ErrNoRows) {
		return MetabufTurn{}, false, nil
	}
	if err != nil {
		return MetabufTurn{}, false, err
	}
	return turn, true, nil
}

// SetMetabufTurn records a metabuf's current member and turn end. It keeps
// the metabuf's ring horizon.
func (s *Store) SetMetabufTurn(ctx context.Context, metabuf string, turn MetabufTurn) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO metabuf_state (metabuf, member, turn_end) VALUES (?, ?, ?)
ON CONFLICT (metabuf) DO UPDATE SET member = excluded.member, turn_end = excluded.turn_end`,
		metabuf, turn.Member, turn.End)
	return err
}

// DeleteMetabufState forgets everything recorded about a metabuf.
func (s *Store) DeleteMetabufState(ctx context.Context, metabuf string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM metabuf_state WHERE metabuf = ?", metabuf)
	return err
}
