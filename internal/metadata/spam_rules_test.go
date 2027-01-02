package metadata_test

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/metadata"
)

func TestSpamRuleHits(t *testing.T) {
	store, err := metadata.Open(t.Context(), filepath.Join(t.TempDir(), metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	a := metadata.SpamRuleHits{Name: "a", Finds: "body\n\ncasino", Hits: 3, Last: time.Unix(5, 6)}
	b := metadata.SpamRuleHits{Name: "b", Finds: "from\nalt.*\nx", Hits: 1, Last: time.Unix(7, 0)}
	for _, list := range [][]metadata.SpamRuleHits{{a, b}, {b}, nil} {
		if err := store.ReplaceSpamRuleHits(t.Context(), list); err != nil {
			t.Fatal(err)
		}
		if got, err := store.SpamRuleHits(t.Context()); err != nil || !reflect.DeepEqual(got, list) {
			t.Errorf("got %+v, %v; want %+v", got, err, list)
		}
	}
}
