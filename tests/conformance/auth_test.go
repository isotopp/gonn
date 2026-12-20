//go:build conformance

package conformance

import (
	"crypto/tls"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// The authentication checks of US-01 and the review's comparison plan,
// item 5: RFC 4643 sections 2.2 and 2.3 at both reader services. Each check
// is a row: DEVIATES when a site's reply breaks the RFC, otherwise same or
// DIFF by the two sites' codes. None fails the run.

// authSite is one site's reader, dialled without a login.
type authSite struct {
	name     string
	dial     func(string, *tls.Config, time.Duration) (*Client, error)
	address  string
	tls      *tls.Config
	password string
}

func authSites(setup *Setup) []authSite {
	return []authSite{
		{"INN", DialSTARTTLS, innReaderAddress, setup.INNTLS, setup.CompareINNPassword},
		{"gonn", DialTLS, gonnImplicitTLSAddress, setup.GonnTLS, setup.CompareGonnPassword},
	}
}

func (s authSite) connect(t *testing.T) *Client {
	t.Helper()
	client, err := s.dial(s.address, s.tls, ioTimeout)
	if err != nil {
		t.Fatalf("%s reader: %v", s.name, err)
	}
	t.Cleanup(func() { client.Close() })
	return client
}

// authReply is a site's reply to one step: the code, and for CAPABILITIES
// the capability labels.
type authReply struct {
	code   int
	labels []string
	err    error
}

func (r authReply) String() string {
	if r.err != nil {
		return "no reply: " + r.err.Error()
	}
	return fmt.Sprint(r.code)
}

// authCheck is one row: the reply each site must give.
type authCheck struct {
	name    string
	rfc     string
	want    string
	conform func(authReply) bool
}

func code(want int) func(authReply) bool {
	return func(r authReply) bool { return r.err == nil && r.code == want }
}

func capabilities(client *Client) authReply {
	response, err := client.Command("CAPABILITIES")
	if err != nil {
		return authReply{err: err}
	}
	reply := authReply{code: response.Code}
	if response.Code == 101 {
		lines, err := client.ReadLines()
		if err != nil {
			return authReply{err: err}
		}
		for _, line := range lines {
			if fields := strings.Fields(line); len(fields) > 0 {
				reply.labels = append(reply.labels, strings.ToUpper(fields[0]))
			}
		}
	}
	return reply
}

func command(client *Client, line string) authReply {
	response, err := client.Command(line)
	return authReply{code: response.Code, err: err}
}

// TestAuthentication runs two sessions at each site: one with the errors
// before a login, and one that logs in and then tries AUTHINFO again.
func TestAuthentication(t *testing.T) {
	setup := requireSetup(t)
	t.Parallel()
	wrong := "wrong-" + runID

	checks := []authCheck{
		{"AUTHINFO capability before login", "RFC 4643 section 2.1", "AUTHINFO listed",
			func(r authReply) bool { return r.code == 101 && slices.Contains(r.labels, "AUTHINFO") }},
		{"MODE READER before login", "RFC 3977 section 5.3", "200, 201 or 502",
			func(r authReply) bool { return r.err == nil && (r.code == 200 || r.code == 201 || r.code == 502) }},
		{"GROUP before login", "RFC 4643 section 2.2", "480", code(480)},
		{"AUTHINFO PASS without USER", "RFC 4643 section 2.3.2", "482", code(482)},
		{"AUTHINFO USER", "RFC 4643 section 2.3.2", "381", code(381)},
		{"AUTHINFO PASS, wrong password", "RFC 4643 section 2.3.2", "481", code(481)},
		{"AUTHINFO USER, second session", "RFC 4643 section 2.3.2", "381", code(381)},
		{"AUTHINFO PASS, right password", "RFC 4643 section 2.3.2", "281", code(281)},
		{"no AUTHINFO capability after login", "RFC 4643 section 2.2", "AUTHINFO not listed",
			func(r authReply) bool { return r.code == 101 && !slices.Contains(r.labels, "AUTHINFO") }},
		{"no MODE-READER capability after login", "RFC 4643 section 2.2", "MODE-READER not listed",
			func(r authReply) bool { return r.code == 101 && !slices.Contains(r.labels, "MODE-READER") }},
		{"AUTHINFO USER after login", "RFC 4643 section 2.2", "502", code(502)},
		{"AUTHINFO PASS after login", "RFC 4643 section 2.2", "502", code(502)},
	}

	replies := make(map[string][]authReply)
	for _, site := range authSites(setup) {
		first := site.connect(t)
		before := capabilities(first)
		got := []authReply{
			before,
			command(first, "MODE READER"),
			command(first, "GROUP "+readerGroup),
			command(first, "AUTHINFO PASS "+wrong),
			command(first, "AUTHINFO USER "+compareUser),
			command(first, "AUTHINFO PASS "+wrong),
		}
		// The first session's MODE READER switched gonn's to reader mode;
		// the second switches before it logs in, as readers do.
		second := site.connect(t)
		if err := second.ModeReader(); err != nil {
			t.Fatalf("%s reader: %v", site.name, err)
		}
		got = append(got,
			command(second, "AUTHINFO USER "+compareUser),
			command(second, "AUTHINFO PASS "+site.password))
		after := capabilities(second)
		got = append(got, after, after,
			command(second, "AUTHINFO USER "+compareUser),
			command(second, "AUTHINFO PASS "+site.password))
		replies[site.name] = got
	}

	for i, c := range checks {
		inn, gonn := replies["INN"][i], replies["gonn"][i]
		detail := fmt.Sprintf("INN %s, gonn %s; want %s (%s)", inn, gonn, c.want, c.rfc)
		result := resultSame
		switch {
		case !c.conform(inn) || !c.conform(gonn):
			result = resultDeviates
		case inn.String() != gonn.String():
			result = resultDiff
		}
		record(t, "auth: "+c.name, result, detail)
	}

	// RFC 4643 sections 2.2 and 2.3.1: never 480 in reply to AUTHINFO.
	for _, site := range []string{"INN", "gonn"} {
		var codes []string
		for i, c := range checks {
			if strings.HasPrefix(c.name, "AUTHINFO ") && !strings.Contains(c.name, "capability") {
				codes = append(codes, replies[site][i].String())
			}
		}
		result := resultPass
		if slices.Contains(codes, "480") {
			result = resultDeviates
		}
		record(t, "auth: never 480 to AUTHINFO, "+site, result,
			fmt.Sprintf("AUTHINFO replies %s (RFC 4643 section 2.2)", strings.Join(codes, " ")))
	}
}
