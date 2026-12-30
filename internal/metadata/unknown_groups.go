package metadata

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"time"
)

// UnknownGroup is what package unknowngroups counts for a group that the site
// does not carry.
type UnknownGroup struct {
	Name string
	// Articles counts the articles that named the group, and Approved those of
	// them with an Approved header.
	Articles, Approved int64
	// First and Last are when the first and the last of them came.
	First, Last time.Time
	// Authors are keyed hashes, see UnknownGroupsKey.
	Authors []uint32
	// Peers are the names of the peers that sent them.
	Peers []string
	// Subject and MessageID are those of the last article.
	Subject, MessageID string
}

// UnknownGroupsKey returns the key of the hashes in UnknownGroup.Authors. The
// first call makes it.
func (s *Store) UnknownGroupsKey(ctx context.Context) ([]byte, error) {
	return s.secret(ctx, "unknown_groups_key")
}

// secret returns the random key of 32 bytes in a table that has nothing else. The
// first call makes it.
func (s *Store) secret(ctx context.Context, table string) ([]byte, error) {
	fresh := make([]byte, 32)
	_, _ = rand.Read(fresh) // It never fails.
	if _, err := s.db.ExecContext(ctx, "INSERT INTO "+table+" (id, key) VALUES (1, ?) ON CONFLICT DO NOTHING", fresh); err != nil {
		return nil, err
	}
	var key []byte
	err := s.db.QueryRowContext(ctx, "SELECT key FROM "+table).Scan(&key)
	return key, err
}

// UnknownGroups returns the stored unknown groups, by name.
func (s *Store) UnknownGroups(ctx context.Context) ([]UnknownGroup, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT name, articles, approved, first, last, authors, peers, subject, message_id FROM unknown_groups ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []UnknownGroup
	for rows.Next() {
		var group UnknownGroup
		var first, last int64
		var authors, peers []byte
		if err := rows.Scan(&group.Name, &group.Articles, &group.Approved, &first, &last, &authors, &peers, &group.Subject, &group.MessageID); err != nil {
			return nil, err
		}
		group.First, group.Last = time.Unix(0, first), time.Unix(0, last)
		for ; len(authors) >= 4; authors = authors[4:] {
			group.Authors = append(group.Authors, binary.BigEndian.Uint32(authors))
		}
		if err := json.Unmarshal(peers, &group.Peers); err != nil {
			return nil, err
		}
		list = append(list, group)
	}
	return list, rows.Err()
}

// ChangeUnknownGroups stores the changed groups in place of any rows they had,
// and deletes the rows of the groups that are gone, in one transaction.
func (s *Store) ChangeUnknownGroups(ctx context.Context, changed []UnknownGroup, gone []string) error {
	names, err := jsonNames(gone)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM unknown_groups WHERE name IN (SELECT value FROM json_each(?))", names); err != nil {
		return err
	}
	put, err := tx.PrepareContext(ctx, `
INSERT OR REPLACE INTO unknown_groups (name, articles, approved, first, last, authors, peers, subject, message_id)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer put.Close()
	for _, group := range changed {
		authors := make([]byte, 0, 4*len(group.Authors))
		for _, author := range group.Authors {
			authors = binary.BigEndian.AppendUint32(authors, author)
		}
		peers, err := jsonNames(group.Peers)
		if err != nil {
			return err
		}
		if _, err := put.ExecContext(ctx, group.Name, group.Articles, group.Approved, group.First.UnixNano(), group.Last.UnixNano(),
			authors, peers, group.Subject, group.MessageID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
