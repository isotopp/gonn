package storage

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/spool"
)

func listed(t *testing.T, m *Manager) RuleList {
	t.Helper()
	list, err := m.ListRules()
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// The list has all of both configurations, since a staged buffer changes no rule.
func TestTheRuleListHasTheStagedState(t *testing.T) {
	site := newTestSite(t)
	manager := site.open()
	if list := listed(t, manager); list.Proposed != nil || list.Text() != "active\ndefault\t*\tdefault\n" {
		t.Errorf("without a proposal: %+v", list)
	}
	if _, err := manager.AddBuffer([]string{"extra", "64KiB", "default"}); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(listed(t, manager))
	if err != nil {
		t.Fatal(err)
	}
	const rules = `"rules":[{"name":"default","groups":"*","to":"default"}]`
	const buffer = `{"name":"default","capacity_bytes":65536,"state":"active","auto_remove":false}`
	want := `{"active":{` + rules + `,"metabufs":[{"name":"default","members":["default"]}],"buffers":[` + buffer + `]},` +
		`"proposed":{` + rules + `,"metabufs":[{"name":"default","members":["default","extra"]}],"buffers":[` + buffer +
		`,{"name":"extra","capacity_bytes":65536,"state":"active","auto_remove":false}]}}`
	if string(data) != want {
		t.Errorf("list = %s\nwant   %s", data, want)
	}

	// Somebody edits the proposal. The text says as little about it as before.
	site.write(draftFilename, "buffers:\n  - {name: default, size: 64KiB}\n  - {name: odd, size: much}\nmetabufs:\n  - {name: empty, members: []}\nrules: []\n")
	staged := listed(t, manager).Proposed
	if odd := staged.Buffers[1]; odd.CapacityBytes != nil || !strings.Contains(odd.CapacityBytesError, "much") {
		t.Errorf("a wrong size is %+v", odd)
	}
	if data, _ := json.Marshal(staged); !strings.HasPrefix(string(data), `{"rules":[],"metabufs":[{"name":"empty","members":[]}`) {
		t.Errorf("empty lists: %s", data)
	}
	site.write(draftFilename, "rulez: []\n")
	if _, err := manager.ListRules(); err == nil {
		t.Error("a proposal that cannot be read is no error")
	}
}

func TestTheUsageOfAMetabuf(t *testing.T) {
	site, manager := newRingSite(t)
	_, data := manager.Active().Buffers["default"].Fill()
	expect := func(size, written int64) {
		t.Helper()
		if usage := manager.Usage(); len(usage) != 1 || usage[0] != (MetabufUsage{Name: "default", Size: size, Written: written}) {
			t.Errorf("usage = %+v; want a size of %d and %d written", usage, size, written)
		}
	}
	expect(3*data, 0)
	raw := []byte("Message-ID: <a@example.net>\r\n\r\nbody\r\n")
	for range 2 {
		_, release, err := manager.Store(t.Context(), manager.Active(), "default", raw, spool.Token{})
		if err != nil {
			t.Fatal(err)
		}
		release()
	}
	if _, _, err := manager.Store(t.Context(), manager.Active(), "default", make([]byte, 1<<20), spool.Token{}); err == nil {
		t.Fatal("an article that is too large was stored")
	}
	written := 2 * spool.RecordSize(len(raw))
	expect(3*data, written)
	// A retired buffer has no room for new articles, and what was written stays.
	if _, err := manager.RetireBuffer(t.Context(), []string{"second"}); err != nil {
		t.Fatal(err)
	}
	expect(2*data, written)
	site.reload(manager)
	expect(2*data, written)
}
