package proposals

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"gonn/internal/groups"
	"gonn/internal/junklist"
	"gonn/internal/unknowngroups"
)

func catalogue(t testing.TB, names ...string) groups.Catalogue {
	t.Helper()
	var list []groups.Group
	for _, name := range names {
		list = append(list, groups.Group{Name: name})
	}
	carried, err := groups.NewCatalogue(list)
	if err != nil {
		t.Fatal(err)
	}
	return carried
}

// deKey is a key for de.* without de.alt.*.
func deKey(group string) (string, bool) {
	if strings.HasPrefix(group, "de.") && !strings.HasPrefix(group, "de.alt.") {
		return "de.*,!de.alt.*", true
	}
	return "", false
}

func TestPropose(t *testing.T) {
	junk, err := junklist.Parse([]byte("alt.spam.*\nsci.lang\n"))
	if err != nil {
		t.Fatal(err)
	}
	site := NewSite(catalogue(t, "de.comp.misc", "sci.lang", "alt.fan.tea", "alt.fan1", "misc.Test"), junk, deKey)
	seen := unknowngroups.Group{Articles: 3, Approved: 2, Authors: 2}
	approved := unknowngroups.Group{Articles: 3, Approved: 3, Authors: 2}
	plain, moderated, good := &Newgroup{}, &Newgroup{Moderated: true}, &Newgroup{Good: true}

	const keyReason = "the key for de.*,!de.alt.* is on, and its signed list says which groups exist"
	for _, c := range []struct {
		rule, group string
		seen        unknowngroups.Group
		newgroup    *Newgroup
		want        Proposal
		err         error
	}{
		{rule: "key", group: "de.rec.tea", seen: seen,
			want: Proposal{Default: Junk, Reason: keyReason, Hierarchy: "de.*,!de.alt.*", Key: true}},
		{rule: "key and newgroup", group: "de.rec.tea", newgroup: plain,
			want: Proposal{Default: Junk, Reason: keyReason + "; the newgroup without a good signature is likely forged", Hierarchy: "de.*,!de.alt.*", Key: true}},
		{rule: "key and signed newgroup", group: "de.rec.tea", newgroup: good,
			want: Proposal{Default: Junk, Reason: "the key for de.*,!de.alt.* is on, but the signed newgroup could not be applied", Hierarchy: "de.*,!de.alt.*", Key: true}},
		{rule: "key before similar", group: "de.comp.mis", seen: seen,
			want: Proposal{Default: Junk, Reason: keyReason, Hierarchy: "de.*,!de.alt.*", Key: true, Similar: "de.comp.misc"}},
		{rule: "outside the pattern of the key", group: "de.alt.tea", seen: seen,
			want: Proposal{Default: Create, Reason: "the site carries groups in de", Hierarchy: "de"}},

		{rule: "case", group: "Alt.fan.Tea", seen: seen,
			want: Proposal{Default: Junk, Reason: "the name differs only in case from alt.fan.tea, which the site carries", Hierarchy: "Alt", Similar: "alt.fan.tea"}},
		{rule: "one letter", group: "alt.fan.teas", seen: seen,
			want: Proposal{Default: Junk, Reason: "the name differs only in one letter from alt.fan.tea, which the site carries", Hierarchy: "alt", Similar: "alt.fan.tea"}},
		{rule: "similar before newgroup", group: "misc.tests", newgroup: moderated,
			want: Proposal{Default: Junk, Reason: "the name differs only in one letter from misc.Test, which the site carries", Hierarchy: "misc", Similar: "misc.Test", Moderated: true}},
		{rule: "similar before the hierarchy", group: "allt.fan.tea", seen: seen,
			want: Proposal{Default: Junk, Reason: "the name differs only in one letter from alt.fan.tea, which the site carries", Hierarchy: "allt", Similar: "alt.fan.tea"}},
		{rule: "one digit is no error", group: "alt.fan2", seen: seen,
			want: Proposal{Default: Create, Reason: "the site carries groups in alt", Hierarchy: "alt"}},

		{rule: "newgroup", group: "alt.new", newgroup: plain,
			want: Proposal{Default: Create, Reason: "a newgroup waits for review", Hierarchy: "alt"}},
		{rule: "newgroup in an uncarried hierarchy", group: "rec.tea", newgroup: moderated,
			want: Proposal{Default: Create, Reason: "a newgroup waits for review", Hierarchy: "rec", Moderated: true}},
		{rule: "carried hierarchy", group: "alt.new", seen: seen,
			want: Proposal{Default: Create, Reason: "the site carries groups in alt", Hierarchy: "alt"}},
		{rule: "uncarried hierarchy", group: "rec.tea", seen: seen,
			want: Proposal{Default: JunkHierarchy, Reason: "the site carries no group in rec", Hierarchy: "rec"}},
		{rule: "name of one part", group: "tea", seen: seen,
			want: Proposal{Default: JunkHierarchy, Reason: "the site carries no group in tea", Hierarchy: "tea"}},

		{rule: "all approved", group: "alt.new", seen: approved,
			want: Proposal{Default: Create, Reason: "the site carries groups in alt", Hierarchy: "alt", MaybeModerated: true}},
		{rule: "all approved, but a newgroup tells", group: "alt.new", seen: approved, newgroup: plain,
			want: Proposal{Default: Create, Reason: "a newgroup waits for review", Hierarchy: "alt"}},

		{rule: "carried", group: "sci.lang", newgroup: plain, err: ErrCarried},
		{rule: "on the junk list", group: "alt.spam.new", newgroup: plain, err: ErrJunkList},
	} {
		if got, err := site.Propose(c.group, c.seen, c.newgroup); got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s: %s: %+v, %v\nwant %+v, %v", c.rule, c.group, got, err, c.want, c.err)
		}
	}
}

func TestSimilar(t *testing.T) {
	index := newNameIndex()
	for _, name := range []string{"a", "alt.fan.tea", "alt.group1", "x.ab", "x.ac", "comp.lang.c++"} {
		index.add(name)
	}
	for name, want := range map[string]string{
		"alt.fan.tea": "alt.fan.tea", "ALT.fan.tea": "alt.fan.tea",
		"blt.fan.tea": "alt.fan.tea", "lt.fan.tea": "alt.fan.tea", "aalt.fan.tea": "alt.fan.tea", // At the start,
		"alt.fan.te": "alt.fan.tea", "alt.fan.tee": "alt.fan.tea", "alt.fan.teaa": "alt.fan.tea", // at the end,
		"alt.fn.tea": "alt.fan.tea", "alt_fan.tea": "alt.fan.tea", "alt.f.an.tea": "alt.fan.tea", // and between.
		"alt.fna.tea": "", "alt.fan": "", "Blt.fan.tee": "",
		"alt.group2": "", "alt.group12": "", "alt.group": "", "alt.groupl": "alt.group1",
		"x.ad": "x.ab", "b": "a", "ab": "a", "comp.lang.c+": "comp.lang.c++", "other": "",
	} {
		if got, _ := index.similar(name); got != want {
			t.Errorf("%s is like %q; want %q", name, got, want)
		}
	}
}

// Every change of one letter is found, wherever the halves meet.
func TestSimilarFindsEveryPlace(t *testing.T) {
	for _, name := range []string{"ab.cd", "ab.cde", "abc.def"} {
		index := newNameIndex()
		index.add(name)
		for i := range len(name) + 1 {
			changed := []string{name[:i] + "x" + name[i:]}
			if i < len(name) {
				changed = append(changed, name[:i]+name[i+1:], name[:i]+"x"+name[i+1:])
			}
			for _, other := range changed {
				if got, _ := index.similar(other); got != name {
					t.Errorf("%s is like %q; want %s", other, got, name)
				}
			}
		}
	}
}

// A full table against a site with very many groups must not keep the operator
// waiting.
func TestManyNamesAreFast(t *testing.T) {
	var names []string
	for i := range 50_000 {
		names = append(names, fmt.Sprintf("alt.binaries.%c%c%c.group", 'a'+i%26, 'a'+i/26%26, 'a'+i/676%26)+strings.Repeat("x", i/17576))
	}
	carried := catalogue(t, names...)
	start := time.Now()
	site := NewSite(carried, junklist.List{}, deKey)
	made := time.Since(start)
	for i := range unknowngroups.MaxGroups {
		if _, err := site.Propose(fmt.Sprintf("alt.binaries.%d.group", i), unknowngroups.Group{}, nil); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("index %v, in all %v", made, time.Since(start))
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("it took %v", took)
	}
}
