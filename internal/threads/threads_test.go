package threads_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/threads"
)

var start = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

// post is an article sent number minutes after start. Its ID and those in
// refs, separated by spaces, are short names: "a" is <a@x>.
func post(number int64, id, refs, subject string) threads.Article {
	a := threads.Article{
		Number:  number,
		Subject: subject,
		Date:    start.Add(time.Duration(number) * time.Minute),
	}
	if id != "" {
		a.MessageID = "<" + id + "@x>"
	}
	var list strings.Builder
	for _, ref := range strings.Fields(refs) {
		list.WriteString(" <" + ref + "@x>")
	}
	a.References = list.String()
	return a
}

// show writes each thread as its root, the roots joined to it, and its
// articles, with a > for each level: "a+b: 1 >2 >>3".
func show(built []threads.Thread) string {
	var lines []string
	for _, thread := range built {
		short := strings.NewReplacer("<", "", "@x>", "")
		line := short.Replace(strings.Join(append([]string{thread.Root}, thread.Joined...), "+")) + ":"
		for _, entry := range thread.Articles {
			line += fmt.Sprintf(" %s%d", strings.Repeat(">", entry.Depth), entry.Number)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func check(t *testing.T, articles []threads.Article, want ...string) {
	t.Helper()
	given := slices.Clone(articles)
	if got := show(threads.Build(articles)); got != strings.Join(want, "\n") {
		t.Errorf("threads:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
	if !slices.Equal(articles, given) {
		t.Error("Build changed its input")
	}
}

func TestRepliesFollowTheirParents(t *testing.T) {
	check(t, nil, "")
	check(t, []threads.Article{
		post(1, "a", "", "one"),
		post(2, "b", "a", "Re: one"),
		post(3, "c", "", "two"),
		post(4, "d", "a b", "Re: one"),
		post(5, "e", "a", "Re: one"),
		post(6, "f", "a b", "Re: one"),
		post(7, "g", "c", "Re: two"),
	},
		"a: 1 >2 >>4 >>6 >5",
		"c: 3 >7")
}

// Subjects differ in these tests, so that only references join.
func TestLostParents(t *testing.T) {
	// The only article left of a thread keeps its root.
	check(t, []threads.Article{post(1, "c", "a b", "one")}, "a: 1")
	// Two articles whose common ancestor b is missing are siblings.
	check(t, []threads.Article{
		post(1, "c", "a b", "one"),
		post(2, "d", "a b c", "two"),
		post(3, "e", "a b", "three"),
	}, "a: 1 >2 3")
	// A missing article inside a thread: its replies move up.
	check(t, []threads.Article{
		post(1, "a", "", "one"),
		post(2, "c", "a b", "two"),
		post(3, "d", "a", "three"),
		post(4, "e", "a b", "four"),
	}, "a: 1 >2 >3 >4")
	// The second list tells where b belongs, which the first does not.
	check(t, []threads.Article{
		post(1, "c", "b", "one"),
		post(2, "d", "a b", "two"),
		post(3, "e", "a", "three"),
	}, "a: 1 2 3")
}

func TestAnArticlesOwnReferencesWin(t *testing.T) {
	for _, number := range []int64{1, 9} {
		// The list of c leaves out b, which says itself that it follows a.
		check(t, []threads.Article{
			post(2, "a", "", "one"),
			post(3, "b", "a", "two"),
			{Number: number, MessageID: "<c@x>", References: "<z@x> <b@x>", Subject: "three", Date: start.Add(time.Hour)},
		}, fmt.Sprintf("a: 2 >3 >>%d", number))
	}
}

func TestLoopsDoNoHarm(t *testing.T) {
	// Of two articles that name each other, the lower number is linked.
	check(t, []threads.Article{post(1, "a", "b", "one"), post(2, "b", "a", "two")}, "b: 2 >1")
	check(t, []threads.Article{post(1, "a", "a", "one")}, "a: 1")
	check(t, []threads.Article{post(1, "c", "a b a b c a", "one")}, "a: 1")
	check(t, []threads.Article{
		post(1, "a", "c", "one"),
		post(2, "b", "a", "two"),
		post(3, "c", "b", "three"),
	}, "c: 3 >1 >>2")
	// The loop is only in missing articles: b follows a and a follows b.
	check(t, []threads.Article{
		post(1, "c", "a b", "one"),
		post(2, "d", "b a", "two"),
	}, "a: 1 2")
}

func TestRepeatedMessageIDs(t *testing.T) {
	// The reply goes to the lower number, whatever the dates are.
	older := post(5, "a", "", "two")
	older.Date = start
	check(t, []threads.Article{older, post(1, "a", "", "one"), post(6, "b", "a", "three")},
		"a: 5",
		"a: 1 >6")
	// Articles without a valid ID are never joined with each other.
	broken := post(3, "", "", "three")
	broken.MessageID = "<no domain>"
	check(t, []threads.Article{post(1, "", "", "one"), post(2, "", "", "two"), broken},
		": 1", ": 2", ": 3")
}

func TestWhatCountsAsAReference(t *testing.T) {
	for _, test := range []struct{ references, inReplyTo, root string }{
		{"<a@x> <b@x>", "<c@x>", "<a@x>"},
		{"<a@x><b@x>", "", "<a@x>"},
		{"<a@x>\r\n\t<b@x>", "", "<a@x>"},
		{"A. Person's message <a@x> of today", "", "<a@x>"},
		{"<broken <a@x>", "", "<a@x>"},
		{"<> <@> <a@> <a b@x> <a>", "<c@x> <d@x>", "<c@x>"},
		{"", "Your message of <yesterday> <c@x> <d@x>", "<c@x>"},
		{"<A@x>", "", "<A@x>"},
		{"<" + strings.Repeat("a", 250) + "@x> <c@x>", "", "<c@x>"},
		{"garbage", "garbage", "<z@x>"},
		{"<a@x", "", "<z@x>"},
	} {
		a := post(1, "z", "", "one")
		a.References, a.InReplyTo = test.references, test.inReplyTo
		if got := threads.Build([]threads.Article{a})[0].Root; got != test.root {
			t.Errorf("References %.40q, In-Reply-To %q: root %.40q; want %q", test.references, test.inReplyTo, got, test.root)
		}
	}
}

// The parent is the last usable reference, whatever follows or precedes it.
func TestTheParentIsTheLastReference(t *testing.T) {
	for _, references := range []string{
		"<a@x> <b@x>",
		"<a@x> <c@x> <b@x> <no id> <@> >",
		"<a@x> >> <b@x> > <",
		"<a@x> <broken <b@x> broken>",
	} {
		reply := post(3, "d", "", "three")
		reply.References = references
		check(t, []threads.Article{post(1, "a", "", "one"), post(2, "b", "a", "two"), reply}, "a: 1 >2 >>3")
	}
}

// Articles of one thread whose references were shortened, as RFC 5537
// allows, stay together.
func TestLongReferences(t *testing.T) {
	var refs strings.Builder
	refs.WriteString("root ")
	for i := range 100_000 {
		fmt.Fprintf(&refs, "r%d ", i)
	}
	check(t, []threads.Article{
		post(1, "a", refs.String(), "one"),
		post(2, "b", "root r99999", "two"),
		post(3, "c", "r99990", "three"),
	}, "root: 1 2 3")
}

// Articles without references join by subject; threads with references of
// their own do, too, when their subjects are equal. The order of a and b
// here is the order of their dates.
func TestEqualSubjectsJoin(t *testing.T) {
	for _, test := range []struct {
		name     string
		articles []threads.Article
		want     []string
	}{
		{"replies without references follow the article", []threads.Article{
			post(1, "a", "", "Hello"),
			post(2, "b", "a", "Re: Hello"),
			post(3, "c", "", "Re: hello"),
			post(4, "d", "", "Aw: [list] HELLO"),
			post(5, "e", "", "Other"),
		}, []string{"a+c+d: 1 >2 >3 >4", "e: 5"}},
		{"also when a reply is older", []threads.Article{
			post(1, "c", "", "Re: Hello"),
			post(2, "a", "", "Hello"),
		}, []string{"a+c: 2 >1"}},
		{"replies alone are siblings", []threads.Article{
			post(1, "b", "", "Re: Hello"),
			post(2, "c", "", "Re: Hello"),
			post(3, "d", "c", "Re: Hello"),
		}, []string{"b+c: 1 2 >3"}},
		{"new articles with one subject are siblings with their replies", []threads.Article{
			post(1, "a", "", "Weekly FAQ"),
			post(2, "b", "a", "Re: Weekly FAQ"),
			post(8, "c", "", "Weekly FAQ"),
			post(9, "d", "c", "Re: Weekly FAQ"),
		}, []string{"a+c: 1 >2 8 >9"}},
		{"an article joins a thread whose beginning is missing", []threads.Article{
			post(1, "c", "a", "Re: Hello"),
			post(2, "d", "", "Re: Hello"),
			post(3, "e", "a", "Re: Hello"),
		}, []string{"a+d: 1 2 3"}},
		{"and so does an article that is no reply", []threads.Article{
			post(1, "b", "", "Hello"),
			post(2, "c", "a", "Re: Hello"),
			post(3, "e", "a", "Re: Hello"),
		}, []string{"b+a: 1 2 3"}},
		{"two threads whose beginnings are missing", []threads.Article{
			post(1, "c", "a", "Re: Hello"),
			post(2, "d", "b", "Re: Hello"),
			post(3, "e", "a", "Re: Hello"),
			post(4, "f", "b", "Re: Hello"),
		}, []string{"a+b: 1 2 3 4"}},
		{"a reply older than two new articles", []threads.Article{
			post(1, "c", "", "Re: Hello"),
			post(2, "a", "", "Hello"),
			post(3, "b", "", "Hello"),
			post(4, "d", "", "Re: Hello"),
		}, []string{"a+c+b+d: 2 >1 3 4"}},
		{"a changed subject stays in its thread", []threads.Article{
			post(1, "a", "", "Hello"),
			post(2, "b", "a", "Bye (was: Hello)"),
			post(3, "c", "a b", "Re: Bye (was: Hello)"),
			post(4, "d", "", "Re: Bye (was: Hello)"),
		}, []string{"a: 1 >2 >>3", "d: 4"}},
		{"empty subjects do not join", []threads.Article{
			post(1, "a", "", ""),
			post(2, "b", "", "Re: "),
		}, []string{"a: 1", "b: 2"}},
	} {
		t.Run(test.name, func(t *testing.T) { check(t, test.articles, test.want...) })
	}
}

func TestTheSubjectIsThatOfTheFirstArticle(t *testing.T) {
	built := threads.Build([]threads.Article{
		post(1, "b", "", "Re: hello world"),
		post(2, "a", "", "[list] Hello World (fwd)"),
		post(3, "c", "", "Hello World"),
	})
	if len(built) != 1 || built[0].Subject != "Hello World" {
		t.Fatalf("threads %+v; want one with the subject Hello World", built)
	}
}

func TestThreadsAreOrderedByTheirOldestArticleThatCounts(t *testing.T) {
	read := func(a threads.Article) threads.Article {
		a.Context = true
		return a
	}
	check(t, []threads.Article{
		read(post(1, "a", "", "one")),
		post(6, "b", "a", "Re: one"),
		post(5, "c", "a", "Re: one"),
		read(post(2, "d", "", "two")),
		post(3, "e", "", "three"),
		post(7, "f", "e", "Re: three"),
		read(post(0, "g", "", "four")),
	}, "e: 3 >7", "a: 1 >5 >6", "g: 0", "d: 2")

	// The date decides, not the number, and the number when dates are equal.
	late, early, same := post(1, "a", "", "one"), post(2, "b", "", "two"), post(3, "c", "", "three")
	late.Date, early.Date, same.Date = start.Add(time.Hour), start, start.In(time.FixedZone("CET", 3600))
	check(t, []threads.Article{late, early, same}, "b: 2", "c: 3", "a: 1")
}

// randomPosts makes articles with references to each other and to missing
// ones, repeated IDs, loops, equal dates and few subjects.
func randomPosts(r *rand.Rand, count int) []threads.Article {
	name := func() string { return fmt.Sprint("m", r.IntN(2*count)) }
	var posts []threads.Article
	for number := range count {
		var refs []string
		for range r.IntN(5) {
			refs = append(refs, name())
		}
		subject := fmt.Sprintf("%ssubject %d", []string{"", "Re: ", "Re: "}[r.IntN(3)], r.IntN(count))
		a := post(int64(number), name(), strings.Join(refs, " "), subject)
		a.Date = start.Add(time.Duration(r.IntN(count)) * time.Minute)
		a.Context = r.IntN(4) == 0
		posts = append(posts, a)
	}
	return posts
}

func TestTheOrderOfTheInputDoesNotMatter(t *testing.T) {
	for seed := range uint64(200) {
		r := rand.New(rand.NewPCG(seed, 9))
		posts := randomPosts(r, 30)
		want := show(threads.Build(posts))
		r.Shuffle(len(posts), func(i, j int) { posts[i], posts[j] = posts[j], posts[i] })
		if got := show(threads.Build(posts)); got != want {
			t.Fatalf("seed %d: threads after a shuffle:\n%s\nbefore:\n%s", seed, got, want)
		}
	}
}

// Whatever the headers say, each article is in one thread once, and no
// deeper than one level below the article before it.
func TestNoArticleIsLost(t *testing.T) {
	for seed := range uint64(200) {
		posts := randomPosts(rand.New(rand.NewPCG(seed, 10)), 30)
		seen := map[int64]bool{}
		for _, thread := range threads.Build(posts) {
			depth := -1
			for _, entry := range thread.Articles {
				if seen[entry.Number] || entry.Depth < 0 || entry.Depth > depth+1 {
					t.Fatalf("seed %d: article %d is at a wrong place in %+v", seed, entry.Number, thread)
				}
				seen[entry.Number], depth = true, entry.Depth
			}
		}
		if len(seen) != len(posts) {
			t.Fatalf("seed %d: %d of %d articles in threads", seed, len(seen), len(posts))
		}
	}
}

// groupOf5000 makes the groups of articles that the benchmark measures.
var groupOf5000 = []struct {
	name string
	make func() []threads.Article
}{
	// Threads of 20 with full references, as in a busy group.
	{"usual", func() []threads.Article {
		return posts5000(func(i int) threads.Article {
			var refs []string
			for j := i - i%20; j < i; j += 1 + j%3 {
				refs = append(refs, fmt.Sprint("m", j))
			}
			return post(int64(i), fmt.Sprint("m", i), strings.Join(refs, " "), fmt.Sprint("Re: [list] subject ", i/20))
		})
	}},
	// One chain, whose references arrive in the worst order for walking up.
	{"chain", func() []threads.Article {
		return posts5000(func(i int) threads.Article {
			return post(int64(5000-i), fmt.Sprint("m", i), fmt.Sprint("m", i+1), "Re: chain")
		})
	}},
	{"equal-subjects", func() []threads.Article {
		return posts5000(func(i int) threads.Article {
			return post(int64(i), fmt.Sprint("m", i), "", []string{"", "Re: "}[i%2]+"equal")
		})
	}},
	// Lists of 1000 missing articles, different in each article.
	{"long-references", func() []threads.Article {
		return posts5000(func(i int) threads.Article {
			var refs strings.Builder
			for j := range 1000 {
				fmt.Fprintf(&refs, "r%d-%d ", i, j)
			}
			return post(int64(i), fmt.Sprint("m", i), refs.String(), fmt.Sprint("subject ", i))
		})
	}},
}

func posts5000(article func(i int) threads.Article) []threads.Article {
	posts := make([]threads.Article, 5000)
	for i := range posts {
		posts[i] = article(i)
	}
	return posts
}

func TestAChainThousandsDeep(t *testing.T) {
	built := threads.Build(groupOf5000[1].make())
	if len(built) != 1 || len(built[0].Articles) != 5000 || built[0].Root != "<m5000@x>" {
		t.Fatalf("%d threads; want one of 5000 articles", len(built))
	}
	for i, entry := range built[0].Articles {
		if entry.Depth != i || entry.Number != int64(i+1) {
			t.Fatalf("entry %d is %+v; want article %d at depth %d", i, entry, i+1, i)
		}
	}
}

func BenchmarkBuild5000(b *testing.B) {
	for _, group := range groupOf5000 {
		b.Run(group.name, func(b *testing.B) {
			posts := group.make()
			b.ReportAllocs()
			for b.Loop() {
				threads.Build(posts)
			}
		})
	}
}

func TestParent(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ references, inReplyTo, want string }{
		{"", "", ""},
		{"<a@x> <b@x>", "<c@x>", "<b@x>"},
		{"<a@x><b@x> (was <broken", "", "<b@x>"},
		{"nothing", "<c@x> from <d@x>", "<c@x>"},
	} {
		if got := threads.Parent(c.references, c.inReplyTo); got != c.want {
			t.Errorf("Parent(%q, %q) = %q; want %q", c.references, c.inReplyTo, got, c.want)
		}
	}
}
