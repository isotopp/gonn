package management_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/apirecord"
	"github.com/isotopp/gonn/internal/management"
)

// TestTheCodeKeepsTheRecord compares the peers' interface with what its
// version promises. The calls answer here with the types that the list of
// promises is made from.
func TestTheCodeKeepsTheRecord(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	var calls []string
	for _, path := range h.service.PeersPaths() {
		got := h.do(request{method: http.MethodOptions, path: strings.ReplaceAll(path, "{peer}", "upstream"), name: feedLogin, secret: feedSecret})
		if got.status != http.StatusMethodNotAllowed {
			t.Fatalf("%s does not tell its methods: %s", path, got.text())
		}
		for method := range strings.SplitSeq(got.header.Get("Allow"), ", ") {
			calls = append(calls, method+" "+path)
		}
	}

	_, tag := h.get()
	saved := h.put(`{"requested":"local.beta"}`, tag)
	if saved.status != http.StatusOK {
		t.Fatalf("a whole PUT = %s", saved.text())
	}
	for _, body := range []string{h.do(request{path: subscriptionPath("upstream"), name: feedLogin, secret: feedSecret}).body, saved.body} {
		var view management.SubscriptionAPIView
		if err := json.Unmarshal([]byte(body), &view); err != nil {
			t.Fatal(err)
		}
		if again, err := json.Marshal(view); err != nil || string(again)+"\n" != body {
			t.Errorf("the answer %s is not a SubscriptionAPIView: %s, %v", body, again, err)
		}
	}
	statistics := json.NewDecoder(strings.NewReader(h.do(request{path: statisticsPath("upstream"), name: feedLogin, secret: feedSecret}).body))
	statistics.DisallowUnknownFields()
	if err := statistics.Decode(new(management.PeerStatisticsView)); err != nil {
		t.Errorf("the statistics are not a PeerStatisticsView: %v", err)
	}
	_, tag = h.get()
	// The one refusal with a text that varies begins as the record says.
	if got := h.put(`{"requested":"["}`, tag); got.status != http.StatusBadRequest || !strings.HasPrefix(got.body, "requested groups: ") {
		t.Errorf("an invalid pattern = %s", got.text())
	}

	code, err := management.Promises(calls, func(call, path string) bool {
		if call != "PUT /peers/api/v1/{peer}/subscription" || path != ".requested" {
			t.Errorf("this test needs a request for %s without %s", call, path)
		}
		return h.put(`{}`, tag).status != http.StatusOK
	})
	if err != nil {
		t.Fatal(err)
	}
	problems, err := apirecord.Check("../apirecord/peers-v1.txt", code)
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range problems {
		t.Error(problem)
	}
}
