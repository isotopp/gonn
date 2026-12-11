package admission

import (
	"net/textproto"
	"slices"
	"testing"
	"time"

	"gonn/internal/article"
	"gonn/internal/groups"
)

// A control message accepted while a reload holds the groups is remembered
// after the reload publishes, not overwritten by the reloaded file.
func TestGroupsReloadKeepsControlMessageAcceptedMeanwhile(t *testing.T) {
	dir := t.TempDir()
	catalogue, err := groups.NewCatalogue([]groups.Group{{Name: "local.admin"}})
	if err != nil {
		t.Fatal(err)
	}
	a := New(Options{Site: dir})
	if _, err := a.SetGroup([]string{"local.admin", "false"}, true); err != nil {
		t.Fatal(err)
	}

	reload, err := a.PrepareGroupsReload()
	if err != nil {
		t.Fatal(err)
	}
	defer reload.Discard()
	const id = "<Create.Group@example.net>"
	control := article.Parsed{
		MessageID: id,
		Headers:   textproto.MIMEHeader{"Control": {"newgroup local.review"}},
	}
	remembered := make(chan struct{})
	go func() {
		a.rememberGroupControl(control)
		close(remembered)
	}()
	select {
	case <-remembered:
		t.Fatal("control message remembered while the reload held the groups")
	case <-time.After(50 * time.Millisecond):
	}
	reload.Commit()
	<-remembered

	want := id + "\tnewgroup local.review\n"
	if listed := a.ListControls(); listed != want {
		t.Fatalf("pending after reload = %q; want %q", listed, want)
	}
	saved, pending, err := ReadGroups(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !saved.Equal(catalogue) || !slices.Equal(pending, []ControlMessage{{MessageID: id, Command: "newgroup", Group: "local.review"}}) {
		t.Fatalf("group file = %v, %v", saved.Entries(), pending)
	}
}
