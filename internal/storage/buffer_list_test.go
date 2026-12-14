package storage

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// jsonRoundTrip passes v through JSON, as the control reply carries it
// from the daemon to the client.
func jsonRoundTrip[T any](t *testing.T, v T) T {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var decoded T
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	return decoded
}

// compactJSON is v as the client prints it, without HTML escaping, on one
// line.
func compactJSON(t *testing.T, v any) string {
	t.Helper()
	var out strings.Builder
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSuffix(out.String(), "\n")
}

// The buffer list text, both the buffers by metabuf and the retained
// articles of one buffer, is the same as before it carried structured
// data.
func TestBufferListTextMatchesTheGoldenCopy(t *testing.T) {
	local := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = local })
	manager := goldenStatsManager(t)
	listed, err := manager.ListBuffers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "buffer-list.txt", jsonRoundTrip(t, listed).Text())
	retained, err := manager.ListRetained(t.Context(), "default", 90*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "buffer-list-default.txt", jsonRoundTrip(t, retained).Text())
}

// The buffer list JSON names each buffer with its metabuf, its capacity
// in bytes, its write state as separate fields and its retained count;
// the retained articles carry their times in RFC 3339.
func TestBufferListJSON(t *testing.T) {
	manager := goldenStatsManager(t)
	listed, err := manager.ListBuffers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := `{"metabufs":[` +
		`{"name":"default","members":["default","extra"]},` +
		`{"name":"idle","members":[]},` +
		`{"name":"loose","members":["loose"]}],` +
		`"buffers":[` +
		`{"name":"default","metabuf":"default","capacity_bytes":65536,"state":"active","auto_remove":false,"ready_for_removal":false,"retained_articles":2},` +
		`{"name":"extra","metabuf":"default","capacity_bytes":65536,"state":"retired","auto_remove":true,"ready_for_removal":true,"retained_articles":0},` +
		`{"name":"loose","metabuf":"loose","capacity_bytes":65536,"state":"active","auto_remove":false,"ready_for_removal":false,"retained_articles":0}]}`
	if got := compactJSON(t, listed); got != want {
		t.Errorf("buffer list JSON = %s\nwant %s", got, want)
	}

	retained, err := manager.ListRetained(t.Context(), "loose", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if got := compactJSON(t, retained); got != `{"buffer":"loose","articles":[]}` {
		t.Errorf("empty retained JSON = %s", got)
	}
	retained, err = manager.ListRetained(t.Context(), "default", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	want = `{"buffer":"default","articles":[` +
		`{"message_id":"<first@example.net>","posted":"2026-11-29T12:34:56Z","posting_cutoff":"2026-11-29T13:34:56Z"},` +
		`{"message_id":"<second@example.net>","posted":"2026-11-30T12:34:56Z","posting_cutoff":"2026-11-30T13:34:56Z"}]}`
	if got := compactJSON(t, retained); got != want {
		t.Errorf("retained JSON = %s\nwant %s", got, want)
	}
	if _, err := manager.ListRetained(t.Context(), "missing", time.Hour); err == nil {
		t.Error("listed the articles of a missing buffer")
	}
}
