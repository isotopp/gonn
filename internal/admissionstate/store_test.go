package admissionstate_test

import (
	"testing"

	"github.com/isotopp/gonn/internal/admissionstate"
)

func TestStoreNamesRoundTrip(t *testing.T) {
	for _, c := range []struct {
		name string
		kind admissionstate.StoreKind
		id   string
	}{
		{admissionstate.CycbuffStore("default"), admissionstate.StoreCycbuff, "default"},
		{admissionstate.ArticlesStore, admissionstate.StoreArticles, ""},
		{admissionstate.MetadataStore, admissionstate.StoreMetadata, ""},
		{admissionstate.QueueStore("down"), admissionstate.StoreQueue, "down"},
	} {
		kind, id := admissionstate.ParseStore(c.name)
		if kind != c.kind || id != c.id {
			t.Errorf("ParseStore(%q) = %v, %q; want %v, %q", c.name, kind, id, c.kind, c.id)
		}
	}
	if got := admissionstate.CycbuffStore("default"); got != "cycbuff:default" {
		t.Errorf("CycbuffStore(default) = %q", got)
	}
	if got := admissionstate.QueueStore("down"); got != "queue:down" {
		t.Errorf("QueueStore(down) = %q", got)
	}
}

func TestParseStoreRefusesOtherNames(t *testing.T) {
	for _, name := range []string{"", "cycbuff:", "queue:", "metadata:x", "articles:x", "queue", "spool:default", "Metadata"} {
		if kind, id := admissionstate.ParseStore(name); kind != admissionstate.StoreUnknown || id != "" {
			t.Errorf("ParseStore(%q) = %v, %q; want unknown", name, kind, id)
		}
	}
}

func TestStoreKindString(t *testing.T) {
	for kind, want := range map[admissionstate.StoreKind]string{
		admissionstate.StoreUnknown:  "unknown",
		admissionstate.StoreCycbuff:  "cycbuff",
		admissionstate.StoreArticles: "articles",
		admissionstate.StoreMetadata: "metadata",
		admissionstate.StoreQueue:    "queue",
	} {
		if got := kind.String(); got != want {
			t.Errorf("%d.String() = %q, want %q", kind, got, want)
		}
	}
}
