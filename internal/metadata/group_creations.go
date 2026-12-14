package metadata

import (
	"context"
	"encoding/json"
	"time"
)

// groupCreationMigration adds the creation time and creator of each
// carried group, for NEWGROUPS and LIST ACTIVE.TIMES (RFC 3977 sections
// 7.3 and 7.6.4). created is in Unix nanoseconds. The group file remains
// the catalogue; the daemon reconciles this table with it at start, which
// times the groups of a site from before the table with the creator gonn.
const groupCreationMigration = `
CREATE TABLE group_creations (
	name    TEXT PRIMARY KEY COLLATE BINARY,
	created INTEGER NOT NULL,
	creator TEXT NOT NULL
) WITHOUT ROWID;
`

const (
	// CreatorGonn is the creator of a group that gonn found carried
	// without a creation time: at the upgrade that added them, or in a
	// group file changed while the daemon was stopped.
	CreatorGonn = "gonn"
	// CreatorOperator is the creator of a group added by command, by a
	// checkgroups script, or by a groups reload.
	CreatorOperator = "operator"
)

// GroupCreation is when a carried group was added, and by whom: an
// operator, the sender of an approved newgroup, or gonn.
type GroupCreation struct {
	Name    string
	Created time.Time
	Creator string
}

// GroupCreations lists the creation time and creator of each carried
// group, by name.
func (s *Store) GroupCreations(ctx context.Context) ([]GroupCreation, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT name, created, creator FROM group_creations ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var creations []GroupCreation
	for rows.Next() {
		var creation GroupCreation
		var created int64
		if err := rows.Scan(&creation.Name, &created, &creation.Creator); err != nil {
			return nil, err
		}
		creation.Created = time.Unix(0, created)
		creations = append(creations, creation)
	}
	return creations, rows.Err()
}

// RecordGroupChanges records, in one transaction, the groups added at
// the time and by the creator given, in place of any row they had, and
// deletes the rows of the groups removed. Each list is one statement,
// however long: a group apply may add tens of thousands of groups.
func (s *Store) RecordGroupChanges(ctx context.Context, added, removed []string, creator string, at time.Time) error {
	addedNames, err := jsonNames(added)
	if err != nil {
		return err
	}
	removedNames, err := jsonNames(removed)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM group_creations WHERE name IN (SELECT value FROM json_each(?))", removedNames); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO group_creations (name, created, creator)
SELECT value, ?, ? FROM json_each(?) WHERE true
ON CONFLICT (name) DO UPDATE SET created = excluded.created, creator = excluded.creator`,
		at.UnixNano(), creator, addedNames); err != nil {
		return err
	}
	return tx.Commit()
}

// jsonNames encodes names as a JSON array for json_each.
func jsonNames(names []string) (string, error) {
	if names == nil {
		names = []string{}
	}
	encoded, err := json.Marshal(names)
	return string(encoded), err
}

// ReconcileGroupCreations brings the table in line with the carried
// groups in one transaction: the rows of groups that stay are kept, the
// groups without a row are recorded at the time and by the creator given,
// and the rows of groups no longer carried are deleted.
func (s *Store) ReconcileGroupCreations(ctx context.Context, carried []string, creator string, at time.Time) error {
	names, err := jsonNames(carried)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM group_creations WHERE name NOT IN (SELECT value FROM json_each(?))", names); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO group_creations (name, created, creator)
SELECT value, ?, ? FROM json_each(?) WHERE true
ON CONFLICT (name) DO NOTHING`, at.UnixNano(), creator, names); err != nil {
		return err
	}
	return tx.Commit()
}
