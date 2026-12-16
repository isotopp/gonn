package articles

import (
	"context"
	"encoding/binary"
	"fmt"
	"slices"
)

// CheckRules reads the whole store and checks the rules in keys.go. It returns
// the number of articles with a body, and of entries in history.
func (s *Store) CheckRules(ctx context.Context) (bodies, history int, err error) {
	type entry struct {
		id int64
		w  week
	}
	rows := map[int64]articleRow{}
	entries := map[hash][]entry{}
	numbered := map[string]string{} // group key -> Message-ID
	references := map[int64][16]byte{}
	marks := map[string]int64{}
	weeks := map[week]span{}
	forgotten := week(0)
	lastID := int64(0)
	err = s.read(ctx, func(v view) error {
		return v.walk(keyRange{}, false, func(key, value []byte) (bool, error) {
			rest := key[1:]
			var err error
			switch key[0] {
			case historyPrefix:
				id, err := decodeNumber(value)
				if err != nil {
					return false, err
				}
				h := hash(rest[2:])
				entries[h] = append(entries[h], entry{id, week(binary.BigEndian.Uint16(rest))})
				history++
			case articlePrefix:
				id := int64(binary.BigEndian.Uint64(rest))
				rows[id], err = decodeArticle(value)
			case groupPrefix:
				numbered[string(key)] = string(value)
			case referencePrefix:
				references[int64(binary.BigEndian.Uint64(rest[16:]))] = [16]byte(rest)
			case markPrefix:
				marks[string(rest)], err = decodeNumber(value)
			case weekPrefix:
				weeks[week(binary.BigEndian.Uint16(rest))], err = decodeSpan(value)
			case metabufPrefix:
				_, err = decodeMetabuf(value)
			case forgottenKey[0]:
				var n int64
				n, err = decodeNumber(value)
				forgotten = week(n)
			case ownerPrefix:
				_, err = decodeOwner(value)
			case lastIDKey[0]:
				lastID, err = decodeNumber(value)
			default:
				err = fmt.Errorf("unknown key %q", key)
			}
			return true, err
		})
	})
	if err != nil {
		return 0, 0, err
	}

	ids := map[int64]bool{}
	for h, found := range entries {
		for _, e := range found {
			if e.id != found[0].id {
				return 0, 0, fmt.Errorf("an article is in history twice, as %d and %d", found[0].id, e.id)
			}
			if e.w == outlived {
				if row, ok := rows[e.id]; !ok || hashOf(row.messageID) != h {
					return 0, 0, fmt.Errorf("history %d outlived its week without an article", e.id)
				}
			} else if _, ok := weeks[e.w]; !ok {
				return 0, 0, fmt.Errorf("history %d is in week %d, which is not listed", e.id, e.w)
			}
		}
		id := found[0].id
		if ids[id] || id > lastID {
			return 0, 0, fmt.Errorf("history ID %d is used twice or is above the last one, %d", id, lastID)
		}
		ids[id] = true
	}
	for id, row := range rows {
		found := entries[hashOf(row.messageID)]
		if !slices.ContainsFunc(found, func(e entry) bool { return e.id == id }) {
			return 0, 0, fmt.Errorf("article %s has the ID %d and the history %v", row.messageID, id, found)
		}
		w := weekOf(row.arrived)
		for _, e := range found {
			if e.w == w && (id < weeks[w].first || id > weeks[w].last) {
				return 0, 0, fmt.Errorf("article %d is outside of the span %v of its week %d", id, weeks[w], w)
			}
			if e.w != w && (e.w != outlived || w > forgotten) {
				return 0, 0, fmt.Errorf("article %d of week %d is in week %d, and week %d is the newest forgotten", id, w, e.w, forgotten)
			}
		}
		if buffer, ok := references[id]; !ok || buffer != row.token.BufferID {
			return 0, 0, fmt.Errorf("article %s is not listed in its buffer", row.messageID)
		}
		for _, group := range row.groups {
			key := string(groupKey(group.Group, uint64(group.Number)))
			messageID, ok := numbered[key]
			if ok == row.withdrawn || ok && messageID != row.messageID {
				return 0, 0, fmt.Errorf("number %d of %s stands for %q, want %s, withdrawn %v",
					group.Number, group.Group, messageID, row.messageID, row.withdrawn)
			}
			delete(numbered, key)
			if group.Number < 1 || group.Number > marks[group.Group] {
				return 0, 0, fmt.Errorf("number %d of %s is above the mark %d", group.Number, group.Group, marks[group.Group])
			}
		}
	}
	if len(numbered) > 0 {
		return 0, 0, fmt.Errorf("%d numbers without an article", len(numbered))
	}
	if len(references) != len(rows) {
		return 0, 0, fmt.Errorf("%d references to %d articles", len(references), len(rows))
	}
	return len(rows), history, nil
}
