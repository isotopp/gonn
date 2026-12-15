//go:build conformance

package conformance

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// The transit comparison: each corpus article is offered to gonn's transit
// listener and, with its own Message-ID, to innd as gonn's peer. Each site
// relays what it takes to the other, and the harness compares the two
// sites' decisions (RFC 5537 section 3.6) per case and direction.

func loadTransitCorpus(t *testing.T) []corpusCase {
	t.Helper()
	cases, err := loadCorpus(os.DirFS(corpusDir))
	if err != nil {
		t.Fatal(err)
	}
	return cases
}

// firstSession opens a streaming session at the site an article goes to
// first in the direction.
func (s *Setup) firstSession(t *testing.T, dir direction) *Client {
	t.Helper()
	client := s.GonnTransit(t)
	if dir.First == innSite {
		client = s.INNTransit(t)
	}
	if response, err := client.Command("MODE STREAM"); err != nil {
		t.Fatalf("%s MODE STREAM: %v", dir.First.Name, err)
	} else if response.Code != 203 {
		t.Logf("%s MODE STREAM: %s; offering without it", dir.First.Name, response)
	}
	return client
}

// runTransitComparison offers the cases in both directions, waits for the
// relays, and compares the sites' decisions. label keeps the Message-IDs of
// its markers apart from those of other tests.
func runTransitComparison(t *testing.T, setup *Setup, cases []corpusCase, label string) (rows []comparison, offers [2][]Response) {
	t.Helper()
	now := time.Now()
	var ids [2][]string
	var transfers [2][]transfer
	var markers [2]string
	for i, dir := range transitDirections {
		client := setup.firstSession(t, dir)
		for _, c := range cases {
			id, raw, err := c.render(renderContext{Direction: dir.Tag, Self: dir.First.Identity, Now: now})
			if err != nil {
				t.Fatal(err)
			}
			response, err := client.TakeThis(id, raw)
			if err != nil {
				t.Fatalf("%s TAKETHIS %s (%s): %v", dir.First.Name, id, c.Name, err)
			}
			ids[i] = append(ids[i], id)
			offers[i] = append(offers[i], response)
			transfers[i] = append(transfers[i], transfer{Offer: response, Arrival: notArrived, Evidence: "not offered"})
		}
		// The marker goes last. Once it has crossed, so has everything the
		// first site relays before it.
		id, article := testArticle("local.one", "transit-marker-"+label+"-"+dir.Tag)
		if response, err := client.TakeThis(id, article); err != nil || response.Code != 239 {
			t.Fatalf("%s TAKETHIS of the marker %s: %v %v", dir.First.Name, id, response, err)
		}
		markers[i] = id
	}

	dialSecond := map[transitSite]func(*testing.T) *Client{innSite: setup.INNReader, gonnSite: setup.GonnReader}
	for i, dir := range transitDirections {
		if response := waitStat(t, dialSecond[dir.Second], markers[i], 223, relayWait); response.Code != 223 {
			t.Fatalf("the marker %s did not reach %s within %s: %s", markers[i], dir.Second.Name, relayWait, response)
		}
	}
	time.Sleep(time.Until(now.Add(blockedWait)))

	for i, dir := range transitDirections {
		reader := dialSecond[dir.Second](t)
		for j, id := range ids[i] {
			x := &transfers[i][j]
			if !x.accepted() {
				continue
			}
			response, err := reader.Command("STAT " + id)
			if err != nil {
				t.Fatalf("%s STAT %s: %v", dir.Second.Name, id, err)
			}
			if dir.Second == gonnSite {
				x.Arrival, x.Evidence = notStored, "STAT "+response.String()
				if response.Code == 223 {
					x.Arrival = arrivedStored
				}
				continue
			}
			got, evidence, err := setup.INN.HistoryArrival(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			x.Arrival, x.Evidence = got, evidence+"; STAT "+response.String()
		}
	}

	var byDirection [2][]comparison
	for j, c := range cases {
		pair := compareCase(caseResult{Case: c, G2I: transfers[0][j], I2G: transfers[1][j]})
		byDirection[0] = append(byDirection[0], pair[0])
		byDirection[1] = append(byDirection[1], pair[1])
	}
	return append(byDirection[0], byDirection[1]...), offers
}

// One row per corpus article and direction.
func TestTransitCorpus(t *testing.T) {
	setup := requireSetup(t)
	t.Parallel()
	cases := loadTransitCorpus(t)
	rows, offers := runTransitComparison(t, setup, cases, "corpus")
	for _, row := range rows {
		compared(t, row.Name(), row.Same, row.Detail)
	}
	// RFC 4644 section 2.5: TAKETHIS answers 239 or 439 (or 400 and closes
	// the connection, which ends the run).
	var odd [2][]string
	for i := range transitDirections {
		for j, response := range offers[i] {
			if response.Code != 239 && response.Code != 439 {
				odd[i] = append(odd[i], cases[j].Name+": "+response.String())
			}
		}
	}
	compared(t, "TAKETHIS replies to the corpus are 239 or 439 (RFC 4644 section 2.5)", len(odd[0])+len(odd[1]) == 0,
		fmt.Sprintf("gonn other: %q; INN other: %q", odd[0], odd[1]))
}

// A deliberate fault: valid-minimal, and a copy whose Path ends in a tail
// entry with dots, which RFC 5536 section 3.1.5 does not allow and only one
// of the sites refuses. The comparison must show exactly one difference,
// on the changed copy.
func TestTransitFaultShowsOneDifference(t *testing.T) {
	setup := requireSetup(t)
	t.Parallel()
	var valid corpusCase
	for _, c := range loadTransitCorpus(t) {
		if c.Name == "valid-minimal" {
			valid = c
		}
	}
	if valid.Name == "" {
		t.Fatal("the corpus has no valid-minimal")
	}
	// Its own name gives it its own Message-ID: TestTransitCorpus offers
	// valid-minimal at the same time, and the second offer of one ID is a
	// duplicate.
	valid.Name = "fault-unchanged"
	fault, err := valid.withReplacement("fault-tail-with-dots", "Path: origin.conformance.test!not-for-mail", "Path: origin.conformance.test!tail.conformance.test")
	if err != nil {
		t.Fatal(err)
	}
	fault.Case, fault.RFC = "valid-minimal changed to end Path in a tail entry with dots", "RFC 5536 section 3.1.5"
	rows, _ := runTransitComparison(t, setup, []corpusCase{valid, fault}, "fault")
	var differences []string
	onFault := 0
	for _, row := range rows {
		t.Logf("%s: same %v: %s", row.Name(), row.Same, row.Detail)
		if !row.Same {
			differences = append(differences, row.Name()+": "+row.Detail)
			if row.Case.Name == fault.Name {
				onFault++
			}
		}
	}
	check(t, "fault: one changed article gives exactly one difference", len(differences) == 1 && onFault == 1,
		fmt.Sprintf("differences: %d, %d on %s: %q", len(differences), onFault, fault.Name, differences))
}

// The streaming checks of RFC 4644, at both sites' transit listeners: the
// harness's peer login at gonn, and gonn's peer login at innd. The test
// articles go to local.blocked, which neither site relays.
func TestTransitStreaming(t *testing.T) {
	setup := requireSetup(t)
	t.Parallel()
	sites := []struct {
		site transitSite
		dial func(*testing.T) *Client
	}{{gonnSite, setup.GonnTransit}, {innSite, setup.INNTransit}}
	command := func(client *Client, site transitSite, line string) Response {
		t.Helper()
		response, err := client.Command(line)
		if err != nil {
			t.Fatalf("%s %s: %v", site.Name, line, err)
		}
		return response
	}
	takeThisAt := func(client *Client, site transitSite, id string, article []byte) Response {
		t.Helper()
		response, err := client.TakeThis(id, article)
		if err != nil {
			t.Fatalf("%s TAKETHIS %s: %v", site.Name, id, err)
		}
		return response
	}
	capabilities := func(client *Client, site transitSite) string {
		t.Helper()
		if response := command(client, site, "CAPABILITIES"); response.Code != 101 {
			return response.String()
		}
		lines, err := client.ReadLines()
		if err != nil {
			t.Fatalf("%s CAPABILITIES: %v", site.Name, err)
		}
		return strings.Join(lines, ", ")
	}

	type replies [2]Response
	var modeStream, modeStreamArgument, checkNew, takeThisNew, checkKnown, takeThisKnown, mismatch, afterMismatch replies
	var capsBefore, capsAfter [2]string
	var mismatchEvidence [2]string
	for i, s := range sites {
		tag := "stream-" + s.site.Name

		client := s.dial(t)
		capsBefore[i] = capabilities(client, s.site)
		modeStream[i] = command(client, s.site, "MODE STREAM")
		capsAfter[i] = capabilities(client, s.site)
		modeStreamArgument[i] = command(s.dial(t), s.site, "MODE STREAM NOW")

		// A fresh session without MODE STREAM.
		client = s.dial(t)
		id, article := testArticle("local.blocked", tag+"-new")
		checkNew[i] = command(client, s.site, "CHECK "+id)
		takeThisNew[i] = takeThisAt(client, s.site, id, article)
		checkKnown[i] = command(client, s.site, "CHECK "+id)
		takeThisKnown[i] = takeThisAt(client, s.site, id, article)

		// TAKETHIS naming one Message-ID, with an article that has another
		// (finding C9).
		offered := messageID(tag + "-offered")
		inside, other := testArticle("local.blocked", tag+"-inside")
		mismatch[i] = takeThisAt(client, s.site, offered, other)
		afterID, _ := testArticle("local.blocked", tag+"-after")
		afterMismatch[i] = command(client, s.site, "CHECK "+afterID)
		mismatchEvidence[i] = storedEvidence(t, setup, s.site, offered, inside)
	}

	for _, row := range []struct {
		name, section string
		want          []int
		got           replies
	}{
		{"MODE STREAM", "RFC 4644 section 2.3", []int{203}, modeStream},
		{"MODE STREAM with an argument", "RFC 4644 section 2.3 and RFC 3977 section 3.2.1", []int{501}, modeStreamArgument},
		{"CHECK of a new article without MODE STREAM", "RFC 4644 sections 2.2 and 2.4", []int{238}, checkNew},
		{"TAKETHIS of a new article without MODE STREAM", "RFC 4644 sections 2.2 and 2.5", []int{239}, takeThisNew},
		{"CHECK of an article the site has", "RFC 4644 section 2.4", []int{438}, checkKnown},
		{"TAKETHIS of an article the site has", "RFC 4644 section 2.5", []int{439}, takeThisKnown},
		{"TAKETHIS whose article has another Message-ID", "RFC 4644 section 2.5 (finding C9)", []int{439}, mismatch},
		{"CHECK after the mismatched TAKETHIS, same session", "RFC 4644 section 2.4", []int{238}, afterMismatch},
	} {
		same, detail := compareStreaming(row.section, row.want, row.got[0], row.got[1])
		if row.got == mismatch {
			detail += ". " + mismatchEvidence[0] + "; " + mismatchEvidence[1]
		}
		compared(t, "streaming: "+row.name, same, detail)
	}
	compared(t, "streaming: MODE STREAM changes no capability", capsBefore[0] == capsAfter[0] && capsBefore[1] == capsAfter[1],
		fmt.Sprintf("gonn before: %s; gonn after: %s; INN before: %s; INN after: %s; RFC 4644 section 2.3", capsBefore[0], capsAfter[0], capsBefore[1], capsAfter[1]))
}

// storedEvidence says whether the site stored the article under either
// Message-ID of a mismatched TAKETHIS.
func storedEvidence(t *testing.T, setup *Setup, site transitSite, ids ...string) string {
	t.Helper()
	var parts []string
	for _, id := range ids {
		if site == innSite {
			_, evidence, err := setup.INN.HistoryArrival(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			parts = append(parts, fmt.Sprintf("INN %s: %s", id, evidence))
			continue
		}
		parts = append(parts, fmt.Sprintf("gonn %s: STAT %s", id, stat(t, setup.GonnReader(t), id)))
	}
	return strings.Join(parts, "; ")
}
