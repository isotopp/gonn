//go:build conformance

package conformance

import (
	"strings"
	"testing"
)

var (
	took    = Response{Code: 239, Text: "<a@b>"}
	refused = Response{Code: 439, Text: "<a@b> 437 Bad"}
)

// compareCase compares the two sites' decisions on one corpus case, one
// row per direction (RFC 5537 section 3.6: a relaying agent accepts or
// rejects each article). A disagreement shows as exactly one difference.
func TestCompareCase(t *testing.T) {
	for _, tc := range []struct {
		name     string
		g2i, i2g transfer
		same     [2]bool
		want     [2]string
	}{
		{"both accept and store",
			transfer{Offer: took, Arrival: arrivedStored}, transfer{Offer: took, Arrival: arrivedStored},
			[2]bool{true, true}, [2]string{"INN stored it after relay", "gonn stored it after relay"}},
		{"both refuse",
			transfer{Offer: refused}, transfer{Offer: refused},
			[2]bool{true, true}, [2]string{"INN refused it too", "gonn refused it too"}},
		{"gonn accepts, INN refuses it after relay and directly",
			transfer{Offer: took, Arrival: arrivedRefused}, transfer{Offer: refused},
			[2]bool{false, true}, [2]string{"INN refused it after relay", "difference is in the gonn → INN row"}},
		{"INN accepts, gonn does not store it after relay and refuses it directly",
			transfer{Offer: refused}, transfer{Offer: took, Arrival: notStored},
			[2]bool{true, false}, [2]string{"difference is in the INN → gonn row", "gonn did not store it after relay"}},
		{"gonn refuses directly but stores INN's relayed copy",
			transfer{Offer: refused}, transfer{Offer: took, Arrival: arrivedStored},
			[2]bool{false, true}, [2]string{"gonn stored INN's relayed copy", "gonn stored it after relay"}},
		{"gonn accepts but does not relay",
			transfer{Offer: took, Arrival: notArrived}, transfer{Offer: took, Arrival: arrivedStored},
			[2]bool{false, true}, [2]string{"INN did not receive it after relay", "gonn stored it after relay"}},
		{"a reply other than 239 or 439 counts as not accepted",
			transfer{Offer: Response{Code: 431}}, transfer{Offer: refused},
			[2]bool{true, true}, [2]string{"gonn 431", "gonn refused it too (431)"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := corpusCase{Name: "case", Case: "What it tests", RFC: "RFC 5536 section 3.1"}
			rows := compareCase(caseResult{Case: c, G2I: tc.g2i, I2G: tc.i2g})
			for i, row := range rows {
				if row.Direction != transitDirections[i] {
					t.Errorf("row %d is for %s", i, row.Direction.Tag)
				}
				if row.Same != tc.same[i] || !strings.Contains(row.Detail, tc.want[i]) {
					t.Errorf("%s: same %v, %q; want %v and %q", row.Direction.Tag, row.Same, row.Detail, tc.same[i], tc.want[i])
				}
				if !strings.HasPrefix(row.Detail, "What it tests (RFC 5536 section 3.1). ") {
					t.Errorf("%s: detail %q does not name the case", row.Direction.Tag, row.Detail)
				}
			}
			if got, want := rows[0].Name(), "gonn → INN: case"; got != want {
				t.Errorf("name %q, want %q", got, want)
			}
		})
	}
}

// Whatever the two sites do, a case whose sites agree on every offer has
// no difference, and one where exactly one site accepts has exactly one.
func TestCompareCaseCountsADisagreementOnce(t *testing.T) {
	offers := []Response{took, refused}
	arrivals := []arrival{notArrived, notStored, arrivedRefused, arrivedStored}
	for _, gonnOffer := range offers {
		for _, innOffer := range offers {
			for _, atINN := range arrivals {
				for _, atGonn := range arrivals {
					g2i := transfer{Offer: gonnOffer, Arrival: atINN}
					i2g := transfer{Offer: innOffer, Arrival: atGonn}
					if !g2i.accepted() {
						g2i.Arrival = notArrived // nothing to relay
					}
					if !i2g.accepted() {
						i2g.Arrival = notArrived
					}
					rows := compareCase(caseResult{G2I: g2i, I2G: i2g})
					differences := 0
					for _, row := range rows {
						if !row.Same {
							differences++
						}
					}
					// The sites agree when each one's direct decision matches
					// what it did with the other's relayed copy, and the two
					// direct decisions match.
					agree := g2i.accepted() == i2g.accepted() &&
						(!g2i.accepted() || atINN == arrivedStored) &&
						(!i2g.accepted() || atGonn == arrivedStored)
					oneSided := g2i.accepted() != i2g.accepted() &&
						(!g2i.accepted() || atINN != arrivedStored) &&
						(!i2g.accepted() || atGonn != arrivedStored)
					switch {
					case agree && differences != 0:
						t.Errorf("%+v %+v: %d differences, want 0", g2i, i2g, differences)
					case oneSided && differences != 1:
						t.Errorf("%+v %+v: %d differences, want 1", g2i, i2g, differences)
					case !agree && differences == 0:
						t.Errorf("%+v %+v: no difference", g2i, i2g)
					}
				}
			}
		}
	}
}

// RFC 4644 checks compare each site's reply with the code the RFC wants.
func TestCompareStreaming(t *testing.T) {
	for _, tc := range []struct {
		gonn, inn Response
		same      bool
		want      string
	}{
		{Response{Code: 203}, Response{Code: 203, Text: "Streaming permitted"}, true, "gonn 203; INN 203 Streaming permitted; RFC 4644 section 2.3 wants 203"},
		{Response{Code: 500}, Response{Code: 203}, false, "gonn 500; INN 203"},
		{Response{Code: 203}, Response{Code: 501}, false, "gonn 203; INN 501"},
	} {
		same, detail := compareStreaming("RFC 4644 section 2.3", []int{203}, tc.gonn, tc.inn)
		if same != tc.same || !strings.Contains(detail, tc.want) {
			t.Errorf("compareStreaming(%v, %v) = %v, %q; want %v, %q", tc.gonn, tc.inn, same, detail, tc.same, tc.want)
		}
	}
	if same, detail := compareStreaming("RFC 4644 section 2.5", []int{239, 439}, took, refused); !same || !strings.Contains(detail, "wants 239 or 439") {
		t.Errorf("two wanted codes: %v, %q", same, detail)
	}
}

// grephistory prints a storage token for a stored article, another line
// for one it remembers without an article, and "not found" otherwise.
func TestHistoryArrival(t *testing.T) {
	for _, tc := range []struct {
		out    string
		status int
		stderr string
		want   arrival
		ok     bool
	}{
		{"@030000000000000000000000000000000000@\n", 0, "", arrivedStored, true},
		{"/dev/null\n", 0, "", arrivedRefused, true},
		{"", 1, "grephistory: not found\n", notArrived, true},
		{"", 1, "permission denied", 0, false},
		{"", 255, "ssh: connect failed", 0, false},
		{"", 0, "", 0, false},
	} {
		got, err := historyArrival([]byte(tc.out), tc.status, tc.stderr)
		if (err == nil) != tc.ok || (tc.ok && got != tc.want) {
			t.Errorf("historyArrival(%q, %d, %q) = %v, %v", tc.out, tc.status, tc.stderr, got, err)
		}
	}
}
