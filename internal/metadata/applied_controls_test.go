package metadata

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func appliedCheckgroups(t *testing.T, store *Store) []AppliedCheckgroups {
	t.Helper()
	applied, err := store.AppliedCheckgroups(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return applied
}

// recordApplied records an applied control whose scope, if it is a
// checkgroups, is one hierarchy.
func recordApplied(t *testing.T, store *Store, applied AppliedControl, dismissed ...string) {
	t.Helper()
	covers := func(group string) bool { return strings.HasPrefix(group, applied.Scope+".") }
	if err := store.RecordAppliedControl(t.Context(), applied, covers, dismissed); err != nil {
		t.Fatal(err)
	}
}

// Recording an applied checkgroups removes the pending entries named and keeps
// its scope and serial, of any length, across a reopen (RFC 5537 §5.2.3). The
// next one applied for the scope replaces the serial. One without a serial and
// a time leaves no trace, and so does dismissing one.
func TestRecordAppliedCheckgroups(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "metadata.sqlite")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	at := time.Unix(1740123000, 0)
	put := func(scope, id, serial string) {
		t.Helper()
		result, err := store.PutPendingControl(ctx, checkgroupsControl(scope, id, serial, at, at), 10, DefaultMaxPendingCheckgroupsBytes)
		if err != nil || result != PendingStored {
			t.Fatalf("put %s = %v, %v", id, result, err)
		}
	}
	apply := func(scope, id, serial string) {
		t.Helper()
		recordApplied(t, store, AppliedControl{Checkgroups: true, Scope: scope, Serial: serial}, id)
	}
	const huge = "123456789012345678901234567890"
	put("de", "<de@example.net>", huge)
	put("comp", "<comp5@example.net>", "5")
	put("news", "<news@example.net>", "")
	put("alt", "<alt@example.net>", "9")
	apply("de", "<de@example.net>", huge)
	apply("comp", "<comp5@example.net>", "5")
	apply("news", "<news@example.net>", "")
	if found, err := store.DeletePendingControl(ctx, "<alt@example.net>"); err != nil || !found {
		t.Fatalf("dismiss = %v, %v", found, err)
	}
	if count, err := store.CountPendingControls(ctx); err != nil || count != 0 {
		t.Fatalf("pending after applying = %d, %v", count, err)
	}
	put("comp", "<comp10@example.net>", "10")
	apply("comp", "<comp10@example.net>", "10")

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if store, err = Open(ctx, path); err != nil {
		t.Fatal(err)
	}
	want := []AppliedCheckgroups{{Scope: "comp", Serial: "10"}, {Scope: "de", Serial: huge}}
	if got := appliedCheckgroups(t, store); !reflect.DeepEqual(got, want) {
		t.Fatalf("applied = %v, want %v", got, want)
	}
	for scope, want := range map[string]string{"comp": "10", "de": huge, "news": "", "alt": "", "comp.lang": "", "COMP": ""} {
		if got, err := store.AppliedCheckgroupsSerial(ctx, scope); err != nil || got != want {
			t.Errorf("serial applied for %s = %q, %v; want %q", scope, got, err, want)
		}
	}
}

// The time of the last applied message is kept for each group and scope, and
// never goes back. A checkgroups without a serial keeps the serial. It takes
// the place of the older times of its groups, so they do not pile up.
func TestAppliedTimes(t *testing.T) {
	store := openTestStore(t)
	at := func(second int64) time.Time { return time.Unix(1740123000+second, 0) }
	group := func(name string, second int64) {
		t.Helper()
		recordApplied(t, store, AppliedControl{Scope: name, Signed: at(second)})
	}
	notBefore := func(second int64, names, scopes []string) {
		t.Helper()
		gotNames, gotScopes, err := store.ControlsNotBefore(t.Context(), at(second))
		slices.Sort(gotNames)
		slices.Sort(gotScopes)
		if err != nil || !slices.Equal(gotNames, names) || !slices.Equal(gotScopes, scopes) {
			t.Fatalf("not before %d: %v, %v, %v; want %v, %v", second, gotNames, gotScopes, err, names, scopes)
		}
	}
	group("de.a", 10)
	group("de.a", 5)
	group("de.b", 20)
	group("comp.a", 10)
	recordApplied(t, store, AppliedControl{Scope: "de.unsigned"})
	notBefore(10, []string{"comp.a", "de.a", "de.b"}, nil)
	notBefore(11, []string{"de.b"}, nil)

	recordApplied(t, store, AppliedControl{Checkgroups: true, Scope: "de", Serial: "7", Signed: at(15)})
	recordApplied(t, store, AppliedControl{Checkgroups: true, Scope: "de", Signed: at(12)})
	notBefore(0, []string{"comp.a", "de.b"}, []string{"de"})
	notBefore(15, []string{"de.b"}, []string{"de"})
	notBefore(16, []string{"de.b"}, nil)
	if got, want := appliedCheckgroups(t, store), []AppliedCheckgroups{{Scope: "de", Serial: "7", Signed: at(15)}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("applied = %v, want %v", got, want)
	}
}

// Forgetting a serial returns it and leaves the other scopes alone, also
// across a reopen; a scope without one has nothing to forget.
func TestForgetAppliedCheckgroups(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "metadata.sqlite")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	signed := time.Unix(1740123000, 0)
	for _, scope := range []string{"comp", "comp.lang"} {
		recordApplied(t, store, AppliedControl{Checkgroups: true, Scope: scope, Serial: "99", Signed: signed})
	}
	for _, want := range []bool{true, false} {
		got, found, err := store.ForgetAppliedCheckgroups(ctx, "comp")
		if err != nil || found != want || found && got != (AppliedCheckgroups{Scope: "comp", Serial: "99", Signed: signed}) {
			t.Fatalf("forget = %v, %v, %v; want %v", got, found, err, want)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if store, err = Open(ctx, path); err != nil {
		t.Fatal(err)
	}
	if got, want := appliedCheckgroups(t, store), []AppliedCheckgroups{{Scope: "comp.lang", Serial: "99", Signed: signed}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("applied = %v, want %v", got, want)
	}
}
