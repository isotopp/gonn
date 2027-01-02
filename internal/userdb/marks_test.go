package userdb_test

import (
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/userdb"
)

const golang = "comp.lang.go"

// Ranges that overlap or touch become one, and one that loses articles is
// split or cut short.
func TestReadRangesJoinAndSplit(t *testing.T) {
	t.Parallel()
	set := userdb.Open(t.TempDir())
	defer closeSet(t, set)
	db := borrow(t, set, alice)
	defer db.Return()
	for _, step := range []struct{ change, want string }{
		{"read 10-12 20-25", "read 10-12 20-25"},
		{"read 14", "read 10-12 14 20-25"},
		{"read 13", "read 10-14 20-25"},
		{"read 26-30 5-9", "read 5-14 20-30"},
		{"read 12-22", "read 5-30"},
		{"read 7-9", "read 5-30"},
		{"read 40 38 39 38-41 50", "read 5-30 38-41 50"},
		{"read 1-60", "read 1-60"},
		{"unread 10-12", "read 1-9 13-60"},
		{"unread 13-14 60 1 30", "read 2-9 15-29 31-59"},
		{"unread 8-40", "read 2-7 41-59"},
		{"unread 8-40", "read 2-7 41-59"},
		{"unread 1-100", ""},
	} {
		mark(t, db, in(golang, 1, 100, step.change))
		if got := marksOf(t, db, golang); got != step.want {
			t.Fatalf("after %q: %q; want %q", step.change, got, step.want)
		}
	}
}

// An article is read, or unread with at most one mark. The last word is that
// of the new change, and within one change later, selected, unread, read win
// in this order. Every change is sent twice, and the second does nothing.
func TestMarksExcludeEachOther(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, before, change, want string }{
		{"read drops marks", "selected 3 4; later 5 6", "read 4-5", "read 4-5; selected 3; later 6"},
		{"selected makes unread", "read 1-9", "selected 4", "read 1-3 5-9; selected 4"},
		{"later makes unread", "read 1-9", "later 1 8-9", "read 2-7; later 1 8 9"},
		{"unread drops marks", "selected 3 4; later 5", "unread 4-5", "selected 3"},
		{"one mark replaces the other", "selected 3; later 5", "selected 5; later 3", "selected 5; later 3"},
		{"finish a group but keep some", "", "read 1-9; selected 3; later 5", "read 1-2 4 6-9; selected 3; later 5"},
		{"undo and select again", "read 1-9", "unread 2-6; selected 4", "read 1 7-9; selected 4"},
		{"all four", "", "read 1-9; unread 2-8; selected 3-7; later 4-5", "read 1 9; selected 3 6 7; later 4 5"},
		{"beyond the newest article", "", "read 18-99; later 30", "read 18-20"},
		{"nothing but the future", "later 20", "read 21-99; selected 21", "later 20"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			set := userdb.Open(t.TempDir())
			defer closeSet(t, set)
			db := borrow(t, set, alice)
			defer db.Return()
			mark(t, db, in(golang, 1, 20, test.before))
			for range 2 {
				mark(t, db, in(golang, 1, 20, test.change))
				if got := marksOf(t, db, golang); got != test.want {
					t.Fatalf("%q after %q: %q; want %q", test.change, test.before, got, test.want)
				}
			}
		})
	}
}

// What lies below a group's lowest article becomes one range with the next
// change in that group, and only there. Nothing comes back there.
func TestChangesTidyWhatIsGone(t *testing.T) {
	t.Parallel()
	set := userdb.Open(t.TempDir())
	defer closeSet(t, set)
	db := borrow(t, set, alice)
	defer db.Return()
	const other = "comp.lang.c"
	const before = "read 2-3 5 8-12 15; selected 4 14; later 6 13"
	mark(t, db, in(golang, 1, 20, before), in(other, 1, 20, before))
	for _, step := range []struct {
		low, high    int64
		change, want string
	}{
		{10, 20, "read 18", "read 1-12 15 18; selected 14; later 13"},
		{14, 20, "", "read 1-13 15 18; selected 14"},
		{16, 20, "unread 1-16; later 3; selected 15-17", "read 1-15 18; selected 16 17"},
		{21, 20, "", "read 1-20"}, // an empty group
		{21, 22, "selected 22", "read 1-20; selected 22"},
	} {
		mark(t, db, in(golang, step.low, step.high, step.change))
		if got := marksOf(t, db, golang); got != step.want {
			t.Fatalf("from %d, after %q: %q; want %q", step.low, step.change, got, step.want)
		}
	}
	if got := marksOf(t, db, other); got != before {
		t.Fatalf("the other group: %q; want %q", got, before)
	}
	mark(t, db, in("new.group", 1, 0, "read 1-5; later 1"))
	if got := marksOf(t, db, "new.group"); got != "" {
		t.Fatalf("a group that never had an article: %q", got)
	}
}

// A refused change, and one the database fails in the middle of, leave
// nothing in any group.
func TestFailedChangeLeavesNothing(t *testing.T) {
	log := captureLog(t)
	dir := t.TempDir()
	set := userdb.Open(dir)
	defer closeSet(t, set)
	db := borrow(t, set, alice)
	defer db.Return()
	const before = "read 1-3 7; selected 9; later 8"
	mark(t, db, in("a", 1, 100, before))

	scattered := func(count int64) (ranges []userdb.Range) {
		for n := range count {
			ranges = append(ranges, userdb.Range{First: 2*n + 1, Last: 2*n + 1})
		}
		return ranges
	}
	good := in("a", 1, 100, "read 5-20; later 1")
	for _, test := range []struct {
		name   string
		change userdb.Change
		want   error
	}{
		{"a range that ends before it begins", in("b", 1, 100, "read 4-3"), userdb.ErrInvalidMarks},
		{"a group named twice", in("a", 1, 100, "read 1"), userdb.ErrInvalidMarks},
		{"too many ranges", userdb.Change{Group: userdb.Group{Name: "b", Low: 1, High: 100}, Read: scattered(userdb.MaxRanges)}, userdb.ErrTooManyMarks},
		{"too many marked articles", in("b", 1, 1<<40, fmt.Sprintf("selected 1-%d; later %d", userdb.MaxMarked, userdb.MaxMarked+1)), userdb.ErrTooManyMarks},
	} {
		if err := db.ChangeMarks(t.Context(), []userdb.Change{good, test.change}); !errors.Is(err, test.want) {
			t.Errorf("%s: %v; want %v", test.name, err, test.want)
		}
	}
	if log.Len() != 0 {
		t.Errorf("a refused change was logged: %s", log)
	}

	file, err := sql.Open("sqlite", filepath.Join(dir, alice+".sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.Exec(`CREATE TRIGGER broken BEFORE INSERT ON marks WHEN NEW.name = 'b'
		BEGIN SELECT raise(ABORT, 'broken'); END`); err != nil {
		t.Fatal(err)
	}
	if err := db.ChangeMarks(t.Context(), []userdb.Change{good, in("b", 1, 100, "read 1-5; later 7")}); err == nil || !strings.Contains(err.Error(), "broken") {
		t.Fatalf("a change the database fails: %v", err)
	}
	if a, b := marksOf(t, db, "a"), marksOf(t, db, "b"); a != before || b != "" {
		t.Fatalf("after failed changes: %q and %q; want %q and nothing", a, b, before)
	}
	mark(t, db, good)
	if got, want := marksOf(t, db, "a"), "read 2-3 5-20; later 1"; got != want {
		t.Fatalf("the good change alone: %q; want %q", got, want)
	}
}

// One change can finish a group of any size, mark 5,000 scattered articles
// in several groups, and keep 5,000 for later.
func TestLargeChangesFit(t *testing.T) {
	t.Parallel()
	set := userdb.Open(t.TempDir())
	defer closeSet(t, set)
	db := borrow(t, set, alice)
	defer db.Return()
	var change []userdb.Change
	for _, name := range []string{"a", "b", "c", "d"} {
		c := in(name, 1, 1<<40, "")
		for n := range int64(5000) {
			c.Read = append(c.Read, userdb.Range{First: 2*n + 1, Last: 2*n + 1})
		}
		change = append(change, c)
	}
	change = append(change, in("whole", 1, 1<<40, "read 1-1099511627776"), in("kept", 1, 5000, "later 1-5000"))
	mark(t, db, change...)
	mark(t, db, change[0])
	marks, err := db.Marks(t.Context(), "d")
	if err != nil || len(marks.Read) != 5000 {
		t.Fatalf("%d ranges, %v; want 5000", len(marks.Read), err)
	}
	if marks, err = db.Marks(t.Context(), "kept"); err != nil || len(marks.Marked) != 5000 {
		t.Fatalf("%d articles kept, %v; want 5000", len(marks.Marked), err)
	}
	if got := marksOf(t, db, "whole"); got != "read 1-1099511627776" {
		t.Fatalf("the finished group: %q", got)
	}
}

// Unread articles are counted from the numbers alone, for many groups at
// once. Marked articles are unread, and what is read outside the group's
// present numbers does not count.
func TestUnreadCounts(t *testing.T) {
	t.Parallel()
	set := userdb.Open(t.TempDir())
	defer closeSet(t, set)
	db := borrow(t, set, alice)
	defer db.Return()
	mark(t, db, in("a", 1, 100, "read 1-10 20-29 90-100; later 5; selected 50"), in("b", 1, 7, "read 1-7"))
	for _, test := range []struct {
		group userdb.Group
		want  int64
	}{
		{userdb.Group{Name: "a", Low: 1, High: 100}, 70},
		{userdb.Group{Name: "a", Low: 25, High: 110}, 70},
		{userdb.Group{Name: "a", Low: 6, High: 95}, 69},
		{userdb.Group{Name: "a", Low: 101, High: 100}, 0},
		{userdb.Group{Name: "b", Low: 3, High: 7}, 0},
		{userdb.Group{Name: "b", Low: 3, High: 8}, 1},
		{userdb.Group{Name: "never read", Low: 4, High: 9}, 6},
		{userdb.Group{Name: "never used", Low: 1, High: 0}, 0},
	} {
		others := []userdb.Group{{Name: "b2", Low: 1, High: 5}, test.group, {Name: "c", Low: 2, High: 4}}
		got, err := db.UnreadCounts(t.Context(), others)
		if err != nil {
			t.Fatal(err)
		}
		if want := []int64{5, test.want, 3}; !slices.Equal(got, want) {
			t.Errorf("unread with %v = %v; want %v", test.group, got, want)
		}
	}
}

// Articles kept for later are listed over all groups, the last one marked
// first, with the time of their first marking.
func TestLaterListsAllGroups(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		set := userdb.Open(t.TempDir())
		defer closeSet(t, set)
		db := borrow(t, set, alice)
		defer db.Return()
		start := time.Now()
		mark(t, db, in("b", 1, 9, "later 3; selected 4"), in("a", 1, 9, "later 8 2; read 1"))
		time.Sleep(time.Minute)
		mark(t, db, in("b", 1, 9, "later 3-4; selected 5"))
		time.Sleep(time.Minute)
		mark(t, db, in("a", 1, 9, "read 8"))
		var got []string
		later, err := db.Later(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, article := range later {
			got = append(got, fmt.Sprintf("%s %d %s", article.Group, article.Number, article.Since.Sub(start)))
		}
		if want := []string{"b 4 1m0s", "a 2 0s", "b 3 0s"}; !slices.Equal(got, want) {
			t.Fatalf("later = %q; want %q", got, want)
		}
	})
}

// Two devices that mark articles of one group at the same time lose nothing.
func TestTwoDevicesMarkAtOnce(t *testing.T) {
	t.Parallel()
	set := userdb.Open(t.TempDir())
	defer closeSet(t, set)
	var devices sync.WaitGroup
	for device := range int64(2) {
		devices.Go(func() {
			for n := device + 1; n <= 100; n += 2 {
				db, err := set.Borrow(t.Context(), alice)
				if err != nil {
					t.Errorf("borrow: %v", err)
					return
				}
				text := fmt.Sprintf("read %d; later %d", n, 100+n)
				if err := db.ChangeMarks(t.Context(), []userdb.Change{in("a", 1, 200, text), in("b", 1, 200, text)}); err != nil {
					t.Errorf("device %d: %v", device, err)
				}
				db.Return()
			}
		})
	}
	devices.Wait()
	db := borrow(t, set, alice)
	defer db.Return()
	mark(t, db, in("a", 1, 200, "read 102-200"), in("b", 1, 200, "read 101-199"))
	if a, b := marksOf(t, db, "a"), marksOf(t, db, "b"); a != "read 1-100 102-200; later 101" || b != "read 1-199; later 200" {
		t.Fatalf("after both devices: %q and %q", a, b)
	}
}

// 10,000 random changes give the same as setting the state of each article
// by itself, in groups whose articles arrive and expire meanwhile.
func TestRandomChangesMatchAPlainSet(t *testing.T) {
	t.Parallel()
	const seeds, calls, groups = 4, 125, 20
	for seed := range uint64(seeds) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				random := rand.New(rand.NewPCG(seed, 8))
				set := userdb.Open(t.TempDir())
				defer closeSet(t, set)
				db := borrow(t, set, alice)
				defer db.Return()
				models := make([]plainGroup, groups)
				numbers := make([]userdb.Group, groups)
				for i := range models {
					numbers[i] = userdb.Group{Name: fmt.Sprint("group.", i), Low: 1, High: 30}
				}
				for call := range calls {
					time.Sleep(time.Second)
					changes := make([]userdb.Change, groups)
					for i := range models {
						group := &numbers[i]
						group.High += random.Int64N(3)
						group.Low = min(group.Low+random.Int64N(3), group.High+1)
						changes[i] = randomChange(random, *group)
						models[i].apply(changes[i])
					}
					mark(t, db, changes...)
					counts, err := db.UnreadCounts(t.Context(), numbers)
					if err != nil {
						t.Fatal(err)
					}
					for i := range models {
						want, unread := models[i].marks(numbers[i])
						if counts[i] != unread {
							t.Fatalf("after %+v: %d unread; want %d", changes[i], counts[i], unread)
						}
						// Reading all groups each time would take most of the test.
						if (call+i)%3 != 0 && call < calls-1 {
							continue
						}
						got, err := db.Marks(t.Context(), numbers[i].Name)
						if err != nil {
							t.Fatal(err)
						}
						if !slices.Equal(got.Read, want.Read) || !slices.Equal(got.Marked, want.Marked) {
							t.Fatalf("after %+v:\ngot  %v\nwant %v", changes[i], got, want)
						}
					}
				}
			})
		})
	}
}

// randomChange has up to three ranges in each list, some of them outside the
// group's numbers.
func randomChange(random *rand.Rand, group userdb.Group) userdb.Change {
	change := userdb.Change{Group: group}
	for _, list := range []*[]userdb.Range{&change.Read, &change.Unread, &change.Selected, &change.Later} {
		for range random.IntN(4) {
			first := group.Low - 5 + random.Int64N(group.High-group.Low+10)
			*list = append(*list, userdb.Range{First: first, Last: first + random.Int64N(1+random.Int64N(12))})
		}
	}
	return change
}

// plainGroup is the state of each article of a group by its number. An unread
// article without a mark has none.
type plainGroup map[int64]plainState

type plainState struct {
	name  string
	since time.Time
}

func (g *plainGroup) apply(change userdb.Change) {
	if *g == nil {
		*g = make(plainGroup)
	}
	for number := int64(1); number <= change.High; number++ {
		state := (*g)[number].name
		if number < change.Low {
			state = "read"
		} else {
			for _, list := range []struct {
				state  string
				ranges []userdb.Range
			}{{"read", change.Read}, {"", change.Unread}, {"selected", change.Selected}, {"later", change.Later}} {
				for _, r := range list.ranges {
					if r.First <= number && number <= r.Last {
						state = list.state
					}
				}
			}
		}
		if state != (*g)[number].name {
			(*g)[number] = plainState{state, time.Now()}
		}
	}
}

func (g plainGroup) marks(group userdb.Group) (marks userdb.Marks, unread int64) {
	for number := int64(1); number <= group.High; number++ {
		switch article := g[number]; article.name {
		case "read":
			if end := len(marks.Read) - 1; end >= 0 && marks.Read[end].Last == number-1 {
				marks.Read[end].Last = number
			} else {
				marks.Read = append(marks.Read, userdb.Range{First: number, Last: number})
			}
			continue
		case "selected", "later":
			marks.Marked = append(marks.Marked, userdb.Mark{Number: number, State: userdb.State(article.name), Since: article.since})
		}
		unread++
	}
	return marks, unread
}

// in makes the change of one group from a text such as
// "read 3-5 8; later 9".
func in(group string, low, high int64, text string) userdb.Change {
	change := userdb.Change{Group: userdb.Group{Name: group, Low: low, High: high}}
	for part := range strings.SplitSeq(text, ";") {
		fields := strings.Fields(part)
		if len(fields) == 0 {
			continue
		}
		var ranges []userdb.Range
		for _, field := range fields[1:] {
			var r userdb.Range
			if n, _ := fmt.Sscanf(field, "%d-%d", &r.First, &r.Last); n == 1 {
				r.Last = r.First
			}
			ranges = append(ranges, r)
		}
		switch fields[0] {
		case "read":
			change.Read = ranges
		case "unread":
			change.Unread = ranges
		case "selected":
			change.Selected = ranges
		case "later":
			change.Later = ranges
		default:
			panic("unknown change " + text)
		}
	}
	return change
}

func mark(t *testing.T, db *userdb.DB, changes ...userdb.Change) {
	t.Helper()
	if err := db.ChangeMarks(t.Context(), changes); err != nil {
		t.Fatalf("change marks: %v", err)
	}
}

// marksOf returns what is stored for a group in the form that in takes.
func marksOf(t *testing.T, db *userdb.DB, group string) string {
	t.Helper()
	marks, err := db.Marks(t.Context(), group)
	if err != nil {
		t.Fatalf("read marks: %v", err)
	}
	return marksText(marks)
}

func marksText(marks userdb.Marks) string {
	var read, selected, later strings.Builder
	for _, r := range marks.Read {
		if r.First == r.Last {
			fmt.Fprintf(&read, " %d", r.First)
		} else {
			fmt.Fprintf(&read, " %d-%d", r.First, r.Last)
		}
	}
	for _, m := range marks.Marked {
		if m.State == userdb.Later {
			fmt.Fprintf(&later, " %d", m.Number)
		} else {
			fmt.Fprintf(&selected, " %d", m.Number)
		}
	}
	var parts []string
	for _, list := range []struct{ name, text string }{
		{"read", read.String()}, {"selected", selected.String()}, {"later", later.String()},
	} {
		if list.text != "" {
			parts = append(parts, list.name+list.text)
		}
	}
	return strings.Join(parts, "; ")
}
