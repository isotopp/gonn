package storage

import (
	"testing"
	"time"
)

// The buffer list text, both the buffers by metabuf and the retained
// articles of one buffer, is the same as before it carried structured
// data.
func TestBufferListTextMatchesTheGoldenCopy(t *testing.T) {
	local := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = local })
	manager := goldenStatsManager(t)
	window := 90 * 24 * time.Hour
	listed, err := manager.ListBuffers(t.Context(), nil, window)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "buffer-list.txt", listed)
	retained, err := manager.ListBuffers(t.Context(), []string{"default"}, window)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "buffer-list-default.txt", retained)
}
