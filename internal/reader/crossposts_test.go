package reader_test

import (
	"slices"
	"testing"

	"github.com/isotopp/gonn/internal/articles"
)

// Crossposts are found by the articles' numbers in one group. Those in
// hidden groups only look like articles in a single group.
func TestWalkCrosspostsShowsOnlyVisibleGroups(t *testing.T) {
	t.Parallel()
	c := newCore(t)
	ctx := t.Context()
	c.change("user.add", "staff", "*", "staff-fixture-password")
	staff, ok := c.Login("staff", "staff-fixture-password")
	if !ok {
		t.Fatal("login refused")
	}
	for _, post := range [][2]string{
		{"local.open", "<alone@example.net>"},
		{"local.hidden,local.open", "<hidden@example.net>"},
		{"local.other,local.hidden,local.open", "<both@example.net>"},
		{"local.open,local.other", "<later@example.net>"},
	} {
		if _, err := c.Post(ctx, staff, postTo(post[0], post[1])); err != nil {
			t.Fatal(err)
		}
	}
	group, _ := c.view(c.login()).Group("local.open")
	for _, test := range []struct {
		first, last int64
		want        []int64
	}{{1, 4, []int64{1, 2}}, {1, 3, []int64{1}}, {4, 1000, []int64{2}}, {5, 9, nil}} {
		var found []int64
		err := group.WalkCrossposts(ctx, test.first, test.last, func(others []articles.GroupMembership) error {
			for _, other := range others {
				if other.Group != "local.other" {
					t.Errorf("an article is said to be in %s", other.Group)
				}
				found = append(found, other.Number)
			}
			return nil
		})
		if err != nil || !slices.Equal(found, test.want) {
			t.Errorf("crossposts of %d to %d: %v, %v; want %v", test.first, test.last, found, err, test.want)
		}
	}
}
