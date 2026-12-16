package nntp_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gonn/internal/nntp"
)

// The clock and zone of the NEWGROUPS tests: 14 December 2026, in a zone
// two hours ahead of UTC.
var (
	newgroupsZone = time.FixedZone("UTC+2", 2*60*60)
	newgroupsNow  = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC).In(newgroupsZone)
)

// The creation times of the test site's groups. The hidden group is as
// new as the empty one, but the reader may not see it.
var (
	carriedCreated   = time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	emptyCreated     = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	moderatedCreated = time.Date(1999, 6, 24, 0, 0, 0, 0, time.UTC)
)

// newgroupsSite is a reader site on the NEWGROUPS clock whose groups have
// creation times. The carried group was added by an approved newgroup
// whose Sender has a display name.
func newgroupsSite(t *testing.T) *testSite {
	t.Helper()
	s := newTestSite(t, nntp.ReaderRole, siteOptions{now: func() time.Time { return newgroupsNow }})
	ctx := context.Background()
	for _, record := range []struct {
		group   string
		creator string
		at      time.Time
	}{
		{carriedGroup, "Hierarchy Admin <admin@example.net>", carriedCreated},
		{emptyGroup, "operator", emptyCreated},
		{hiddenGroup, "operator", emptyCreated},
		{moderatedGroup, "gonn", moderatedCreated},
	} {
		if err := s.controls.RecordGroupChanges(ctx, []string{record.group}, nil, record.creator, record.at); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// NEWGROUPS of RFC 3977 §7.3: the visible groups created at or after the
// date and time, in LIST ACTIVE format (§7.6.3), UTC with GMT and the
// server's local zone without it.
func TestNewgroups(t *testing.T) {
	s := newgroupsSite(t)
	s.file("<one@example.net>", carriedGroup, "one\r\n")
	c := s.reader()
	const reply = "231 List of new newsgroups follows"
	carried, empty, moderated := carriedGroup+" 1 1 y", emptyGroup+" 0 1 y", moderatedGroup+" 0 1 n"
	for _, test := range []struct {
		command string
		want    []string
	}{
		// At or after: the empty group was created at 00:00:00 UTC.
		{"NEWGROUPS 20261201 000000 GMT", []string{empty}},
		{"NEWGROUPS 20261130 235959 GMT", []string{empty}},
		{"newgroups 20261201 000000 gmt", []string{empty}},
		// An empty list is a valid answer (§7.3.2).
		{"NEWGROUPS 20261201 000001 GMT", nil},
		{"NEWGROUPS 20991231 235959 GMT", nil},
		// Seconds 60 allow for a leap second.
		{"NEWGROUPS 20261130 235960 GMT", []string{empty}},
		{"NEWGROUPS 19990624 000000 GMT", []string{carried, empty, moderated}},
		{"NEWGROUPS 19990624 000001 GMT", []string{carried, empty}},
		{"NEWGROUPS 20260601 100000 GMT", []string{carried, empty}},
		// Without GMT, the time is the server's, two hours ahead of UTC.
		{"NEWGROUPS 20261201 020000", []string{empty}},
		{"NEWGROUPS 20261201 020001", nil},
		{"NEWGROUPS 20261201 000000", []string{empty}},
		// The century rule of §7.3.2: a two-digit year up to the current
		// one (26) is in this century, a later one in the previous.
		{"NEWGROUPS 261201 000000 GMT", []string{empty}},
		{"NEWGROUPS 261201 000001 GMT", nil},
		{"NEWGROUPS 271201 000000 GMT", []string{carried, empty, moderated}},
		{"NEWGROUPS 990624 000001 GMT", []string{carried, empty}},
		{"NEWGROUPS 000101 000000 GMT", []string{carried, empty}},
	} {
		t.Run(test.command, func(t *testing.T) {
			expectLines(t, c.doBlock(test.command, reply), test.want...)
		})
	}
	// The lines are LIST ACTIVE's for the same groups.
	expectLines(t, c.doBlock("NEWGROUPS 19700101 000000 GMT", reply),
		c.doBlock("LIST ACTIVE", "215 List of newsgroups follows")...)
}

// With GMT, the century rule goes by the year in UTC. West of Greenwich
// the new year has begun there some hours before it begins here.
func TestNewgroupsCenturyAtNewYear(t *testing.T) {
	now := time.Date(2027, 1, 1, 1, 0, 0, 0, time.UTC).In(time.FixedZone("UTC-5", -5*60*60))
	s := newTestSite(t, nntp.ReaderRole, siteOptions{now: func() time.Time { return now }})
	if err := s.controls.RecordGroupChanges(context.Background(), []string{emptyGroup}, nil, "operator", emptyCreated); err != nil {
		t.Fatal(err)
	}
	c := s.reader()
	const reply = "231 List of new newsgroups follows"
	expectLines(t, c.doBlock("NEWGROUPS 270101 000000 GMT", reply))
	// Here it is still 2026, so 27 without GMT is 1927.
	expectLines(t, c.doBlock("NEWGROUPS 270101 000000", reply), emptyGroup+" 0 1 y")
}

// NEWGROUPS with arguments RFC 3977 §7.3.1 does not allow answers 501
// (§3.2.1), and leaves the session usable.
func TestNewgroupsInvalidArguments(t *testing.T) {
	c := newgroupsSite(t).reader()
	for _, args := range []string{
		"", "20261201", "2026120 000000", "202612011 000000", "2026120a 000000", "+2026121 000000",
		"20261301 000000", "20261200 000000", "20261232 000000", "20260230 000000", "20260001 000000",
		"20261201 00000", "20261201 0000000", "20261201 240000", "20261201 006000", "20261201 000061",
		"20261201 00000a", "20261201 000000 UTC", "20261201 000000 GMT extra", "20261201 000000 +0200",
		"261301 000000 GMT", "20261201 000000 <local.*>",
	} {
		c.write("NEWGROUPS " + args + "\r\n")
		c.expectLine("501 Invalid date or time")
	}
	expectLines(t, c.doBlock("NEWGROUPS 20261201 000000 GMT", "231 List of new newsgroups follows"), emptyGroup+" 0 1 y")
}

// LIST ACTIVE.TIMES of RFC 3977 §7.6.4: name, creation time in seconds
// since 1970, and creator, for the visible groups, limited by a wildmat.
func TestListActiveTimes(t *testing.T) {
	c := newgroupsSite(t).reader()
	const reply = "215 Group creation times follow"
	carried := fmt.Sprintf("%s %d admin@example.net", carriedGroup, carriedCreated.Unix())
	empty := fmt.Sprintf("%s %d operator", emptyGroup, emptyCreated.Unix())
	moderated := fmt.Sprintf("%s %d gonn", moderatedGroup, moderatedCreated.Unix())
	expectLines(t, c.doBlock("LIST ACTIVE.TIMES", reply), carried, empty, moderated)
	expectLines(t, c.doBlock("list active.times", reply), carried, empty, moderated)
	expectLines(t, c.doBlock("LIST ACTIVE.TIMES local.*,!local.e*", reply), carried, moderated)
	expectLines(t, c.doBlock("LIST ACTIVE.TIMES local.e*", reply), empty)
	expectLines(t, c.doBlock("LIST ACTIVE.TIMES "+hiddenGroup, reply))
	expectLines(t, c.doBlock("LIST ACTIVE.TIMES other.*", reply))
	for _, wildmat := range []string{"local.*,,local.carried", "!local.*", "local.[a-z]*", "a!b"} {
		c.write("LIST ACTIVE.TIMES " + wildmat + "\r\n")
		c.expectLine("501 Invalid wildmat")
	}
}

// A carried group without a creation time is left out of NEWGROUPS and
// LIST ACTIVE.TIMES, as RFC 3977 §7.3.2 and §7.6.4 allow.
func TestGroupsWithoutCreationTimes(t *testing.T) {
	c := newTestSite(t, nntp.ReaderRole, siteOptions{}).reader()
	expectLines(t, c.doBlock("NEWGROUPS 19700101 000000 GMT", "231 List of new newsgroups follows"))
	expectLines(t, c.doBlock("LIST ACTIVE.TIMES", "215 Group creation times follow"))
}
