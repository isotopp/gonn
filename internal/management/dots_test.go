package management

import "testing"

// A Message-ID may have "/../" in it. In the path of a call it is one part,
// with its slashes encoded, and has to reach the readers' interface.
func TestOnlyAWholePartOfDotsLeadsUpwards(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]bool{
		"/handbooks/../metrics": true,
		"/handbooks/..":         true,
		"/handbooks/%2e%2E/x":   true,
		"/handbooks/.%2e/x":     true,
		"/readers/api/v1/articles/%3Ca%2F..%2Fb@x.test%3E": false,
		"/readers/api/v1/articles/%3Ca..b@x.test%3E":       false,
		"/handbooks/operator/handbook/05-configuration":    false,
	} {
		if got := leadsUpwards(path); got != want {
			t.Errorf("%s: got %t", path, got)
		}
	}
}
