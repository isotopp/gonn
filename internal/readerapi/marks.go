package readerapi

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"

	"gonn/internal/articles"
	"gonn/internal/reader"
	"gonn/internal/userdb"
)

// maxCrossposted is how many article numbers of a call are looked up for
// crossposts, the newest ones. It bounds the time of a call that finishes a
// group with very many unread articles.
const maxCrossposted = 100_000

var errTooManyMarks = &apiError{status: http.StatusRequestEntityTooLarge, code: "too_large",
	text: "One call can have at most " + strconv.Itoa(userdb.MaxRanges-1) + " numbers and ranges, and mark at most " +
		strconv.Itoa(userdb.MaxMarked) + " articles selected or later."}

// numbers are the articles in an element of a list: a number, or a range
// as [first, last]. Anything else is kept as the zero value, so that the
// error can name the list.
type numbers userdb.Range

func (n *numbers) UnmarshalJSON(data []byte) error {
	*n = numbers{}
	ends := make([]int64, 1, 2)
	if data[0] != '[' {
		if json.Unmarshal(data, &ends[0]) != nil {
			return nil
		}
		ends = append(ends, ends[0])
	} else if json.Unmarshal(data, &ends) != nil || len(ends) != 2 {
		return nil
	}
	if ends[0] >= 1 && ends[0] <= ends[1] {
		*n = numbers{ends[0], ends[1]}
	}
	return nil
}

// markChange is the body of POST /marks.
type markChange struct {
	Group    string    `json:"group"`
	Read     []numbers `json:"read"`
	Unread   []numbers `json:"unread"`
	Selected []numbers `json:"selected"`
	Later    []numbers `json:"later"`
}

// ranges checks the lists and returns them as a change of a group.
func (m *markChange) ranges(group userdb.Group) (userdb.Change, error) {
	change := userdb.Change{Group: group}
	for _, list := range []struct {
		name string
		from []numbers
		to   *[]userdb.Range
	}{
		{"read", m.Read, &change.Read}, {"unread", m.Unread, &change.Unread},
		{"selected", m.Selected, &change.Selected}, {"later", m.Later, &change.Later},
	} {
		for _, n := range list.from {
			if n == (numbers{}) {
				return change, badRequest(`"` + list.name + `" can only have article numbers, and ranges such as [4813, 4821].`)
			}
			*list.to = append(*list.to, userdb.Range(n))
		}
	}
	return change, nil
}

// changedGroup is a group in the answer to POST /marks.
type changedGroup struct {
	Name   string `json:"name"`
	Unread int64  `json:"unread"`
}

// postMarks marks articles of a group.
//
// Whether an article is read holds for the article, so it changes in every
// group the account may see. The marks selected and later belong to the
// group they were made in. An article that gets one there becomes unread
// everywhere if it was read; otherwise Undo could not bring back all that
// "read" took.
//
// Only articles whose state turns are looked up. The others had it before,
// and so had their crossposts.
func (s *service) postMarks(c *call, in markChange) (any, error) {
	group, ok := c.View.Group(in.Group)
	if !ok {
		return nil, errNotFound
	}
	// Between finding out what turns and changing it, the marks must stay as
	// they are. Otherwise two devices could leave an article read in one
	// group and unread in another.
	done, err := s.marking.take(c.Context(), c.Identity.AccountID())
	if err != nil {
		return nil, err
	}
	defer done()
	// Read once: what arrives from now on is not part of the change.
	present, err := presentNumbers(c.Context(), group)
	if err != nil {
		return nil, err
	}
	change, err := in.ranges(present)
	if err != nil {
		return nil, err
	}
	read, unread, err := c.DB.Turned(c.Context(), change)
	if errors.Is(err, userdb.ErrTooManyMarks) {
		return nil, errTooManyMarks
	} else if err != nil {
		return nil, err
	}

	// The lookup can take seconds.
	c.DB.Return()
	changes, changed, err := findCrossposts(c, group, read, unread)
	if err != nil {
		return nil, err
	}
	db, err := s.users.BorrowExisting(c.Context(), c.Identity.AccountID())
	if err != nil {
		return nil, err
	}
	defer db.Return()
	// A client that goes away must not leave the change half done. Sent
	// again, it would not look for the crossposts of what is read already.
	ctx := context.WithoutCancel(c.Context())
	for _, batch := range splitChanges(change, changes) {
		if err := db.ChangeMarks(ctx, batch); err != nil {
			return nil, err
		}
	}

	counts, err := unreadCounts(ctx, db, changed)
	if err != nil {
		return nil, err
	}
	answer := make([]changedGroup, len(changed))
	for i, group := range changed {
		answer[i] = changedGroup{group.Name, counts[i]}
	}
	return struct {
		Groups []changedGroup `json:"groups"`
	}{answer}, nil
}

func presentNumbers(ctx context.Context, group reader.Group) (userdb.Group, error) {
	marks, err := group.Watermarks(ctx)
	return userdb.Group{Name: group.Name, Low: int64(marks.Low()), High: marks.High}, err
}

// findCrossposts returns the changes in other groups that go with articles
// of group that turn read or unread, by name, and all groups that change,
// beginning with group itself.
func findCrossposts(c *call, group reader.Group, read, unread []userdb.Range) ([]userdb.Change, []reader.Group, error) {
	type turned struct{ read, unread []int64 }
	others := make(map[string]*turned)
	find := func(ranges []userdb.Range, list func(*turned) *[]int64) error {
		return walkCrossposts(c.Context(), group, newest(ranges, maxCrossposted), func(m articles.GroupMembership) {
			if others[m.Group] == nil {
				others[m.Group] = new(turned)
			}
			numbers := list(others[m.Group])
			*numbers = append(*numbers, m.Number)
		})
	}
	if err := find(read, func(t *turned) *[]int64 { return &t.read }); err != nil {
		return nil, nil, err
	}
	if err := find(unread, func(t *turned) *[]int64 { return &t.unread }); err != nil {
		return nil, nil, err
	}

	var changes []userdb.Change
	changed := []reader.Group{group}
	for _, name := range slices.Sorted(maps.Keys(others)) {
		other, _ := c.View.Group(name) // The walk gives visible groups only.
		present, err := presentNumbers(c.Context(), other)
		if err != nil {
			return nil, nil, err
		}
		changes = append(changes, userdb.Change{Group: present, Read: toRanges(others[name].read), Unread: toRanges(others[name].unread)})
		changed = append(changed, other)
	}
	return changes, changed, nil
}

// walkCrossposts calls visit for each other visible group that an article
// in the ranges is in. The ranges are in order and do not overlap.
func walkCrossposts(ctx context.Context, group reader.Group, ranges []userdb.Range, visit func(articles.GroupMembership)) error {
	for _, r := range ranges {
		err := group.WalkCrossposts(ctx, r.First, r.Last, func(others []articles.GroupMembership) error {
			for _, other := range others {
				visit(other)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// newest returns the last count numbers of ranges that are in order.
func newest(ranges []userdb.Range, count int64) []userdb.Range {
	for i, r := range slices.Backward(ranges) {
		if size := r.Last - r.First + 1; size < count {
			count -= size
			continue
		}
		kept := slices.Clone(ranges[i:])
		kept[0].First = r.Last - count + 1
		return kept
	}
	return ranges
}

// toRanges joins numbers that follow each other.
func toRanges(numbers []int64) []userdb.Range {
	slices.SortFunc(numbers, cmp.Compare[int64])
	var ranges []userdb.Range
	for _, number := range numbers {
		if end := len(ranges) - 1; end >= 0 && number <= ranges[end].Last+1 {
			ranges[end].Last = number
		} else {
			ranges = append(ranges, userdb.Range{First: number, Last: number})
		}
	}
	return ranges
}

// splitChanges puts the change of the group itself and those of crossposts
// into batches of at most userdb.MaxRanges, where each entry for a group
// counts as one more. Usually that is one batch. The group itself is whole
// and in the first one.
func splitChanges(own userdb.Change, others []userdb.Change) [][]userdb.Change {
	batches := [][]userdb.Change{{own}}
	room := userdb.MaxRanges - 1 - len(own.Read) - len(own.Unread) - len(own.Selected) - len(own.Later)
	for _, rest := range others {
		for len(rest.Read)+len(rest.Unread) > 0 {
			if room < 2 {
				batches = append(batches, nil)
				room = userdb.MaxRanges
			}
			room--
			part := userdb.Change{Group: rest.Group}
			part.Read, rest.Read = cutAt(rest.Read, room)
			room -= len(part.Read)
			part.Unread, rest.Unread = cutAt(rest.Unread, room)
			room -= len(part.Unread)
			last := len(batches) - 1
			batches[last] = append(batches[last], part)
		}
	}
	return batches
}

// cutAt splits ranges into the first count and the others.
func cutAt(ranges []userdb.Range, count int) (first, rest []userdb.Range) {
	count = min(count, len(ranges))
	return ranges[:count], ranges[count:]
}
