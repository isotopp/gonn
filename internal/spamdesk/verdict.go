package spamdesk

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/spamhits"
)

// TestResult is the reply of gonn spam test.
type TestResult struct {
	MessageID string `json:"message_id"`
	// Result is accepted or dropped.
	Result string `json:"result"`
	// AcceptedBy is the accept rule that the article fits, or empty.
	AcceptedBy string `json:"accepted_by"`
	// Exempt says that the filter leaves the article out.
	Exempt bool       `json:"exempt"`
	Hits   []foundHit `json:"hits"`
}

// TestStored tests the article with a Message-ID.
func (d *Desk) TestStored(ctx context.Context, id string) (TestResult, error) {
	raw, _, err := d.admission.StoredArticle(ctx, id)
	if err == nil && raw == nil {
		err = fmt.Errorf("the article %s is not here", id)
	}
	if err != nil {
		return TestResult{}, err
	}
	return d.Test(raw)
}

// Test says what the spam filter would do with an article now. Nothing is counted.
func (d *Desk) Test(raw []byte) (TestResult, error) {
	verdict, err := d.admission.LookForSpam(raw, d.pathIdentity())
	if err != nil {
		return TestResult{}, err
	}
	header, _, _ := bytes.Cut(raw, []byte("\r\n\r\n"))
	id := articletext.Fields(header, "message-id")["message-id"]
	test := TestResult{
		MessageID: strings.TrimSpace(string(id)), Result: spamhits.Accepted,
		AcceptedBy: verdict.AcceptedBy, Exempt: verdict.Exempt, Hits: []foundHit{},
	}
	if verdict.Drop {
		test.Result = spamhits.Dropped
	}
	for _, hit := range verdict.Hits {
		test.Hits = append(test.Hits, foundHit{Check: string(hit.Check), Rule: hit.Rule, Count: hit.Count, Limit: hit.Limit, Action: string(hit.Action)})
	}
	return test, nil
}

// Text says what would become of the article, and lists the hits.
func (t TestResult) Text() string {
	switch {
	case t.Exempt:
		return "would pass: the filter leaves it out, since all carried groups that it names are moderated\n"
	case t.AcceptedBy != "":
		return "would pass: the rule " + t.AcceptedBy + " accepts it\n"
	case len(t.Hits) == 0:
		return "would pass: no check or rule hits\n"
	}
	var out strings.Builder
	if t.Result == spamhits.Dropped {
		out.WriteString("would be dropped\n")
	} else {
		out.WriteString("would pass, and be reported\n")
	}
	w := tabwriter.NewWriter(&out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "CHECK\tCOUNT\tACTION")
	for _, hit := range t.Hits {
		fmt.Fprintln(w, hit.columns())
	}
	_ = w.Flush()
	return out.String()
}
