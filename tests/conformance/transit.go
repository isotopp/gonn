//go:build conformance

package conformance

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// innTransitAddress is the stunnel in front of innd that gonn's outbound
// feed uses (inn-setup.md). Through it the harness offers articles to
// innd as gonn's peer, so INN decides on each corpus article as a relaying
// agent, as gonn does on its transit listener.
const (
	innTransitAddress = "192.168.1.10:1563" // implicit TLS
	innPeerUser       = "gonn-conformance"
)

// transitSite is one end of the transit comparison.
type transitSite struct {
	Name     string
	Identity string // its Path identity
}

var (
	gonnSite = transitSite{"gonn", "gonn-conformance.test"}
	innSite  = transitSite{"INN", "server.home.koehntopp.de"}
)

// direction is one way through the two sites: the harness offers an
// article to First, which relays it to Second.
type direction struct {
	Tag           string
	First, Second transitSite
}

// transitDirections are gonn → INN, then INN → gonn.
var transitDirections = [2]direction{{"g2i", gonnSite, innSite}, {"i2g", innSite, gonnSite}}

// arrival is what the second site did with an article the first relayed.
type arrival int

const (
	notArrived     arrival = iota // not in INN's history
	notStored                     // gonn's reader answers 430
	arrivedRefused                // in INN's history without an article
	arrivedStored                 // stored: in INN's history with a token, or served by gonn
)

func (a arrival) String() string {
	switch a {
	case notArrived:
		return "did not receive it"
	case notStored:
		return "did not store it"
	case arrivedRefused:
		return "refused it"
	case arrivedStored:
		return "stored it"
	}
	return "arrival " + strconv.Itoa(int(a))
}

// transfer is one direction's observation of a corpus case: the first
// site's reply to TAKETHIS, and what the second site did after relay.
type transfer struct {
	Offer    Response
	Arrival  arrival
	Evidence string // how the arrival was read
}

// accepted reports whether the first site took the article (RFC 4644
// section 2.5: 239).
func (t transfer) accepted() bool { return t.Offer.Code == 239 }

// caseResult is a corpus case observed in both directions.
type caseResult struct {
	Case     corpusCase
	G2I, I2G transfer
}

// comparison is one report row: a case in one direction.
type comparison struct {
	Direction direction
	Case      corpusCase
	Same      bool
	Detail    string
}

func (c comparison) Name() string {
	return c.Direction.First.Name + " → " + c.Direction.Second.Name + ": " + c.Case.Name
}

// compareCase compares the sites' decisions on a case, one row per
// direction. In each direction the first site decides on the harness's
// offer and the second on the first's relayed copy. When the first site
// refuses, the second never sees the article in that direction, so its
// own decision comes from the other direction: if it accepted and the
// first site still refused its relayed copy, the difference is shown in
// that other row only, so a disagreement counts once.
func compareCase(r caseResult) [2]comparison {
	transfers := [2]transfer{r.G2I, r.I2G}
	var rows [2]comparison
	for i, dir := range transitDirections {
		this, other := transfers[i], transfers[1-i]
		first, second := dir.First.Name, dir.Second.Name
		row := comparison{Direction: dir, Case: r.Case}
		switch {
		case this.accepted():
			row.Same = this.Arrival == arrivedStored
			row.Detail = fmt.Sprintf("%s %s; %s %s after relay (%s).", first, this.Offer, second, this.Arrival, this.Evidence)
		case !other.accepted():
			row.Same = true
			row.Detail = fmt.Sprintf("%s %s; %s refused it too (%s).", first, this.Offer, second, other.Offer)
		case other.Arrival == arrivedStored:
			row.Detail = fmt.Sprintf("%s %s; %s accepted it (%s), and %s stored %s's relayed copy (%s).", first, this.Offer, second, other.Offer, first, second, other.Evidence)
		default:
			row.Same = true
			row.Detail = fmt.Sprintf("%s %s; %s accepted it (%s): the difference is in the %s → %s row.", first, this.Offer, second, other.Offer, second, first)
		}
		row.Detail = fmt.Sprintf("%s (%s). %s", r.Case.Case, r.Case.RFC, row.Detail)
		rows[i] = row
	}
	return rows
}

// compareStreaming compares each site's reply with the codes the RFC
// section wants.
func compareStreaming(section string, want []int, gonn, inn Response) (bool, string) {
	codes := make([]string, len(want))
	for i, code := range want {
		codes[i] = strconv.Itoa(code)
	}
	wanted := func(r Response) bool {
		for _, code := range want {
			if r.Code == code {
				return true
			}
		}
		return false
	}
	return wanted(gonn) && wanted(inn), fmt.Sprintf("gonn %s; INN %s; %s wants %s", gonn, inn, section, strings.Join(codes, " or "))
}

// historyArrival reads grephistory's answer for a Message-ID: a storage
// token for a stored article, another line for one INN remembers without
// an article (refused, or cancelled), and "not found" with status 1 for
// one it never had.
func historyArrival(stdout []byte, status int, stderr string) (arrival, error) {
	out := bytes.TrimSpace(stdout)
	switch {
	case status == 0 && bytes.HasPrefix(out, []byte("@")):
		return arrivedStored, nil
	case status == 0 && len(out) > 0:
		return arrivedRefused, nil
	case status == 1 && strings.Contains(stderr, "not found"):
		return notArrived, nil
	}
	return 0, fmt.Errorf("grephistory: status %d, output %q, error %q", status, out, strings.TrimSpace(stderr))
}

// HistoryArrival asks INN's history about a Message-ID, and returns the
// arrival with grephistory's output as the evidence.
func (inn *INN) HistoryArrival(ctx context.Context, messageID string) (arrival, string, error) {
	out, err := inn.Run(ctx, "grephistory", messageID)
	status, stderr := 0, ""
	var remote *RemoteError
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &remote) && errors.As(err, &exit):
		status, stderr = exit.ExitCode(), remote.Stderr
	default:
		return 0, "", err
	}
	got, err := historyArrival(out, status, stderr)
	if err != nil {
		return 0, "", fmt.Errorf("%s: %w", messageID, err)
	}
	evidence := "history " + strings.TrimSpace(string(out))
	if got == notArrived {
		evidence = "history: not found"
	}
	return got, evidence, nil
}

// INNTransit logs in to innd through the stunnel of gonn's outbound feed,
// as the peer gonn-conformance.
func (s *Setup) INNTransit(t *testing.T) *Client {
	t.Helper()
	return s.dial(t, "INN transit", DialTLS, innTransitAddress, s.INNTLS, false, innPeerUser, s.GonnToINNPassword)
}
