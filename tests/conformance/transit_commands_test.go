//go:build conformance

package conformance

import (
	"fmt"
	"strings"
	"testing"
)

// The mandatory commands on the transit service (RFC 3977 section 3.4 and
// Appendix B: CAPABILITIES, HEAD, HELP, QUIT and STAT on every server;
// US-03), and CHECK of a Message-ID that NNTP allows but RFC 5536 does not
// (RFC 3977 section 9.8 against RFC 5536 section 3.1.3), at both sites'
// transit listeners. The article goes to local.blocked, which neither site
// relays.
func TestTransitMandatoryCommands(t *testing.T) {
	setup := requireSetup(t)
	t.Parallel()
	sites := []struct {
		site transitSite
		dial func(*testing.T) *Client
	}{{gonnSite, setup.GonnTransit}, {innSite, setup.INNTransit}}

	type replies [2]Response
	steps := []struct {
		name, section string
		command       func(id string) string
		want          []int
	}{
		{"HELP", "RFC 3977 section 7.2", func(string) string { return "HELP" }, []int{100}},
		{"HEAD of an article the site has", "RFC 3977 section 6.2.2", func(id string) string { return "HEAD " + id }, []int{221}},
		{"STAT of an article the site has", "RFC 3977 section 6.2.4", func(id string) string { return "STAT " + id }, []int{223}},
		{"STAT of an unknown Message-ID", "RFC 3977 section 6.2.4", func(string) string { return "STAT " + messageID("transit-unknown") }, []int{430}},
		{"HEAD of a number, no group", "RFC 3977 sections 3.4 and 6.2.2", func(string) string { return "HEAD 1" }, []int{412}},
		{"STAT without an argument, no group", "RFC 3977 sections 3.4 and 6.2.4", func(string) string { return "STAT" }, []int{412}},
		{"CHECK of a Message-ID without @", "RFC 4644 section 2.4 and RFC 3977 section 9.8", func(string) string { return "CHECK <transit-no-at." + runID + ">" }, []int{238, 431, 438}},
	}
	got := make([]replies, len(steps))
	for i, s := range sites {
		client := s.dial(t)
		id, article := testArticle("local.blocked", "transit-commands-"+s.site.Name)
		if response := takeThis(t, client, id, article); response.Code != 239 {
			t.Fatalf("%s: TAKETHIS of the article for HEAD and STAT: %s", s.site.Name, response)
		}
		for j, step := range steps {
			line := step.command(id)
			response, err := client.Command(line)
			if err != nil {
				t.Fatalf("%s %s: %v", s.site.Name, line, err)
			}
			if multiLine(line, response.Code) {
				if _, err := client.ReadLines(); err != nil {
					t.Fatalf("%s %s: read lines: %v", s.site.Name, line, err)
				}
			}
			got[j][i] = response
		}
	}
	for j, step := range steps {
		same, detail := compareStreaming(step.section, step.want, got[j][0], got[j][1])
		if !same && strings.HasPrefix(step.name, "CHECK") {
			detail = fmt.Sprintf("%s (RFC 5536 section 3.1.3 makes such an article invalid, so 438 is the expected refusal)", detail)
		}
		compared(t, "transit: "+step.name, same, detail)
	}
}
