package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/storage"
)

// The tests of the web admin app use this answer of GET /site. See
// internal/adminapi/examples_test.go.
func TestTheExampleOfTheSite(t *testing.T) {
	t.Parallel()
	checkWebExample(t, "site.json", webSite{
		Name: "news.example.net", Version: "v0.8.0", UptimeSeconds: 273900,
		Listeners: listenerAddresses{NNTPImplicitTLS: "[::]:563", NNTPStartTLS: "[::]:119", ManagementHTTPS: "[::]:8443"},
	})
}

// The answer of GET /journal. Some names in it are hostile.
func TestTheExampleOfTheJournal(t *testing.T) {
	t.Parallel()
	at := func(day, hour, minute, second int) time.Time {
		return time.Date(2026, 12, day, hour, minute, second, 0, time.UTC)
	}
	checkWebExample(t, "journal.json", changeLog{Entries: []loggedChange{
		{ID: 812, Kind: metadata.ChangeEntry, Time: at(30, 14, 5, 12), By: "kris", Action: "group.apply", About: []string{"local.a", "local.b"}, AboutCount: 5, Details: "changes=5"},
		{ID: 811, Kind: metadata.ChangeEntry, Time: at(30, 14, 3, 5), By: "command", Action: "group.remove", About: []string{"<img src=x onerror=boom()>"}, AboutCount: 1,
			Error: `group "<img src=x onerror=boom()>" is not carried`},
		{ID: 810, Kind: metadata.ChangeEntry, Time: at(29, 9, 0, 0), By: "<script>boom()</script>", Action: "user.rotate", About: []string{"\u202egnp.\u2066<b>alice</b>"}, AboutCount: 1},
		{ID: 809, Kind: metadata.ChangeEntry, Time: at(29, 8, 59, 58), By: "command", Action: "reload", About: []string{}},
	}})
}

// The app asks before it empties a queue or removes a peer in the words of the commands.
func TestTheExampleOfThePeerQuestions(t *testing.T) {
	t.Parallel()
	checkWebExample(t, "peer-questions.json", map[string]string{
		"purge": purgeQuestion("both.example", 12), "remove": removeQuestion("both.example", 12, 2),
	})
}

// The question before a sync, with every kind of change.
func TestTheExampleOfTheStoragePlan(t *testing.T) {
	t.Parallel()
	const gib = 1 << 30
	size := func(n int64) *int64 { return &n }
	active := storage.ListedConfiguration{
		Rules:    []storage.ListedRule{{Name: "default", Groups: "*", To: "main"}},
		Metabufs: []storage.ListedMetabuf{{Name: "main", Members: []string{"main1"}}, {Name: "old", Members: []string{}}},
		Buffers:  []storage.ConfiguredBuffer{{Name: "main1", CapacityBytes: size(100 * gib), State: "active"}},
	}
	proposed := storage.ListedConfiguration{
		Rules:    []storage.ListedRule{{Name: "local", Groups: "local.*", To: "local"}, active.Rules[0]},
		Metabufs: []storage.ListedMetabuf{active.Metabufs[0], {Name: "local", Members: []string{"local"}}},
		Buffers:  []storage.ConfiguredBuffer{active.Buffers[0], {Name: "local", CapacityBytes: size(10 * gib), State: "active"}},
	}
	checkWebExample(t, "storage-plan.json", syncPlan{
		SyncPlan: storage.SyncPlan{
			Shown: "Zm9vYmFyYmF6cXV4MTIzNA", Rules: &storage.RuleList{Active: active, Proposed: &proposed},
			Makes: []storage.PlannedBuffer{{Name: "local", Metabuf: "local", Bytes: 10 * gib}}, Bytes: 10 * gib,
			MakesMetabufs: []string{"local"}, DeletesMetabufs: []string{"old"},
		},
		FreeBytes: size(30 * gib), KeepFreeBytes: gib,
	})
}

func checkWebExample(t *testing.T, name string, value any) {
	t.Helper()
	example, err := os.ReadFile(filepath.Join("..", "..", "internal", "adminapi", "examples", name))
	if err != nil {
		t.Fatal(err)
	}
	answer, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if err := json.Unmarshal(answer, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(example, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the answer is not the example %s:\n%s", name, answer)
	}
}
