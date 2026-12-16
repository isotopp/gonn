package userdb

import (
	"context"
	"database/sql"
)

// Turned returns which articles the change would make read that are unread
// now, and the other way round. It refuses what ChangeMarks refuses, and
// changes nothing. The caller can so learn what else belongs to the change,
// such as the crossposts of these articles, before it makes it.
func (d *DB) Turned(ctx context.Context, change Change) (read, unread []Range, err error) {
	prepared, err := prepareAll([]Change{change})
	if err != nil {
		return nil, nil, err
	}
	p := prepared[0]
	wanted := join(p.unread, p.marked)
	touched := join(p.read, wanted)
	if len(touched) == 0 {
		return nil, nil, nil
	}
	var old []Range
	err = d.transact(ctx, func(tx *sql.Tx) (err error) {
		old, err = readRanges(ctx, tx, p.Name, touched[0].First, touched[len(touched)-1].Last)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return without(p.read, old), without(wanted, without(wanted, old)), nil
}
