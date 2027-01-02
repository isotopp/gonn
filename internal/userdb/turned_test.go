package userdb_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/isotopp/gonn/internal/userdb"
)

// Turned names only the articles whose read state a change would turn, and
// changes nothing itself.
func TestTurned(t *testing.T) {
	t.Parallel()
	set := userdb.Open(t.TempDir())
	defer closeSet(t, set)
	db := borrow(t, set, alice)
	defer db.Return()
	before := in(golang, 1, 20, "read 5-10; later 12")
	mark(t, db, before)
	for _, test := range []struct {
		change       string
		read, unread []userdb.Range
	}{
		{"read 5-10", nil, nil},
		{"read 1-30", []userdb.Range{{First: 1, Last: 4}, {First: 11, Last: 20}}, nil},
		{"read 9-14; later 13; selected 6", []userdb.Range{{First: 11, Last: 12}, {First: 14, Last: 14}}, []userdb.Range{{First: 6, Last: 6}}},
		{"unread 1-7; later 7-8 12", nil, []userdb.Range{{First: 5, Last: 8}}},
	} {
		read, unread, err := db.Turned(t.Context(), in(golang, 1, 20, test.change))
		if err != nil || !slices.Equal(read, test.read) || !slices.Equal(unread, test.unread) {
			t.Errorf("%q turns %v read and %v unread, %v; want %v and %v", test.change, read, unread, err, test.read, test.unread)
		}
	}
	if got := marksOf(t, db, golang); got != "read 5-10; later 12" {
		t.Errorf("Turned changed the marks: %q", got)
	}
	if _, _, err := db.Turned(t.Context(), in(golang, 1, userdb.MaxMarked+1, "later 1-99999")); !errors.Is(err, userdb.ErrTooManyMarks) {
		t.Errorf("too many: %v", err)
	}
	if _, _, err := db.Turned(t.Context(), in(golang, 1, 20, "read 9-8")); !errors.Is(err, userdb.ErrInvalidMarks) {
		t.Errorf("a range that ends before it begins: %v", err)
	}
}
