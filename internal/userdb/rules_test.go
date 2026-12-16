package userdb_test

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"gonn/internal/userdb"
)

func rule(value string) userdb.Rule {
	return userdb.Rule{Effect: userdb.Hide, Field: userdb.BySubject, Value: value, Groups: "*"}
}

// Rules keep their IDs, which no later rule gets, and a rule that is added
// again gets only its new end.
func TestRules(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		set := userdb.Open(dir)
		db := borrow(t, set, alice)
		soon := time.Now().Add(time.Hour).Truncate(time.Second)
		first := addRule(t, db, rule("a"))
		ends := rule("b")
		ends.Expires = soon
		second := addRule(t, db, ends)
		if again := addRule(t, db, rule("b")); again.ID != second.ID || !again.Expires.IsZero() {
			t.Errorf("the same rule again: %+v; want the ID %d and no end", again, second.ID)
		}
		second.Effect, second.Field, second.Groups, second.Expires = userdb.Select, userdb.ByAuthor, "a.*", soon
		if err := db.ChangeRule(t.Context(), second); err != nil {
			t.Fatal(err)
		}
		last := addRule(t, db, rule("c"))
		if err := db.RemoveRule(t.Context(), last.ID); err != nil {
			t.Fatal(err)
		}
		for what, err := range map[string]error{
			"change": db.ChangeRule(t.Context(), last), "remove": db.RemoveRule(t.Context(), last.ID),
		} {
			if !errors.Is(err, userdb.ErrNoRule) {
				t.Errorf("%s a removed rule: %v; want ErrNoRule", what, err)
			}
		}
		db.Return()
		closeSet(t, set)

		set = userdb.Open(dir)
		defer closeSet(t, set)
		db = borrow(t, set, alice)
		defer db.Return()
		if next := addRule(t, db, rule("d")); next.ID <= last.ID {
			t.Errorf("a new rule has the ID %d of a removed one", next.ID)
		} else if got, want := rules(t, db), []userdb.Rule{first, second, next}; !reflect.DeepEqual(got, want) {
			t.Errorf("rules = %+v; want %+v", got, want)
		}
	})
}

// Expired rules stay to be seen for 30 days, and count for the limit.
func TestRulesExpireAndAreLimited(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		set := userdb.Open(t.TempDir())
		defer closeSet(t, set)
		db := borrow(t, set, alice)
		defer db.Return()
		ends := rule("ends")
		ends.Expires = time.Now().Add(time.Hour).Truncate(time.Second)
		addRule(t, db, ends)
		for i := range userdb.MaxRules - 1 {
			addRule(t, db, rule(fmt.Sprint(i)))
		}
		time.Sleep(30 * 24 * time.Hour)
		if _, err := db.AddRule(t.Context(), rule("more")); !errors.Is(err, userdb.ErrTooManyRules) {
			t.Errorf("one rule too many: %v; want ErrTooManyRules", err)
		}
		addRule(t, db, rule("5")) // It is there.
		if got := len(rules(t, db)); got != userdb.MaxRules {
			t.Errorf("%d rules; want %d", got, userdb.MaxRules)
		}
		time.Sleep(time.Hour + time.Second)
		if got := len(rules(t, db)); got != userdb.MaxRules-1 {
			t.Errorf("%d rules 30 days after one expired; want %d", got, userdb.MaxRules-1)
		}
		addRule(t, db, rule("more"))
	})
}

// The newest own posts are kept, each once.
func TestOwnPosts(t *testing.T) {
	t.Parallel()
	set := userdb.Open(t.TempDir())
	defer closeSet(t, set)
	db := borrow(t, set, alice)
	defer db.Return()
	for i := range userdb.MaxOwnPosts + 1 {
		if err := db.AddOwnPost(t.Context(), fmt.Sprintf("<%d@x>", i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.AddOwnPost(t.Context(), "<1@x>"); err != nil {
		t.Fatal(err)
	}
	own, err := db.OwnPosts(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(own) != userdb.MaxOwnPosts || own["<0@x>"] || !own["<1@x>"] || !own[fmt.Sprintf("<%d@x>", userdb.MaxOwnPosts)] {
		t.Errorf("%d own posts, the first %v, the second %v", len(own), own["<0@x>"], own["<1@x>"])
	}
}

func addRule(t *testing.T, db *userdb.DB, rule userdb.Rule) userdb.Rule {
	t.Helper()
	added, err := db.AddRule(t.Context(), rule)
	if err != nil {
		t.Fatal(err)
	}
	return added
}

func rules(t *testing.T, db *userdb.DB) []userdb.Rule {
	t.Helper()
	list, err := db.Rules(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return list
}
