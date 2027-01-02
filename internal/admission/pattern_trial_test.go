package admission_test

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/admission"
)

func TestTryPatterns(t *testing.T) {
	t.Parallel()
	s := newReviewSite(t, 1)
	for i := range admission.MaxTried + 1 {
		s.carry(fmt.Sprintf("local.g%02d", i))
	}
	s.carry("comp.test")
	for patterns, want := range map[string]string{
		"":                 `{"valid":true,"count":0,"groups":[]}`,
		"comp.*,!sci.*":    `{"valid":true,"count":1,"groups":["comp.test"]}`,
		"comp.*,!comp.*":   `{"valid":true,"count":0,"groups":[]}`,
		"comp.*,lo..cal":   `{"valid":false,"problem":"invalid group pattern \"lo..cal\"","count":0,"groups":[]}`,
		"comp.test,!lo*":   `{"valid":false,"problem":"invalid group pattern \"!lo*\"","count":0,"groups":[]}`,
		"local.g07,local.": `{"valid":false,"problem":"invalid group pattern \"local.\"","count":0,"groups":[]}`,
	} {
		trial, err := s.service.TryPatterns([]string{patterns})
		if got, _ := json.Marshal(trial); err != nil || string(got) != want {
			t.Errorf("%q: %s, %v; want %s", patterns, got, err, want)
		}
	}
	// The tests of the web admin app use these answers.
	example, err := os.ReadFile("../adminapi/examples/patterns.json")
	if err != nil {
		t.Fatal(err)
	}
	var examples []admission.PatternTrial
	if err := json.Unmarshal(example, &examples); err != nil {
		t.Fatal(err)
	}
	for i, patterns := range []string{"comp.*", "lo..cal"} {
		if got, err := s.service.TryPatterns([]string{patterns}); err != nil || !reflect.DeepEqual(got, examples[i]) {
			t.Errorf("%+v is not the example %+v", got, examples[i])
		}
	}
	trial, err := s.service.TryPatterns([]string{"local.*"})
	if err != nil || trial.Count != admission.MaxTried+1 || len(trial.Groups) != admission.MaxTried || trial.Groups[0] != "local.g00" {
		t.Errorf("%+v, %v", trial, err)
	}
	for _, both := range []struct {
		limit, request string
		want           string
	}{
		{"local.*,!local.g07", "local.g07,local.g08,comp.*", `{"valid":true,"count":1,"groups":["local.g08"]}`},
		{"*", "", `{"valid":true,"count":0,"groups":[]}`},
		{"*", "lo..cal", `{"valid":false,"problem":"invalid group pattern \"lo..cal\"","count":0,"groups":[]}`},
	} {
		trial, err := s.service.TryPatterns([]string{both.limit, both.request})
		if got, _ := json.Marshal(trial); err != nil || string(got) != both.want {
			t.Errorf("both: %s, %v; want %s", got, err, both.want)
		}
	}
	if _, err := s.service.TryPatterns(nil); err == nil || !strings.Contains(err.Error(), "expected") {
		t.Errorf("without patterns: %v", err)
	}
}
