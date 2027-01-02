package control_test

import (
	"os/user"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/control"
)

func TestUserOf(t *testing.T) {
	root, err := user.LookupId("0")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		said string
		id   int
		want string
	}{
		{"alice", 4242, "alice"}, {"", 77, ""}, {"", 0, root.Username}, {"", 987654321, "987654321"},
		{"al\x1b\xffice\n", 77, "alice"}, {"\n", 77, ""}, {strings.Repeat("a", 100), 77, strings.Repeat("a", 61) + "…"},
	} {
		control.PretendUsers(t, 77, c.id)
		if got := control.UserOf(nil, c.said); got != c.want {
			t.Errorf("said %q, user %d: %q; want %q", c.said, c.id, got, c.want)
		}
	}
}

// Only what is entered in the journal says who ran it. A daemon that does not know that
// field yet has done nothing, and is asked again without it.
func TestExchangeSaysWhoUsedSudo(t *testing.T) {
	t.Setenv("SUDO_USER", "alice")
	with, without := `{"action":"group.add","args":["local.a"],"user":"alice"}`+"\n", `{"action":"group.add","args":["local.a"]}`+"\n"
	for _, c := range []struct {
		reply, action string
		want          []string
	}{
		{`{"output":"done"}`, "group.add", []string{with}},
		{`{"output":"done"}`, "group.list", []string{strings.Replace(without, "add", "list", 1)}},
		{`{"error":"no such group"}`, "group.add", []string{with}},
		{`{"error":"json: unknown field \"user\""}`, "group.add", []string{with, without}},
	} {
		d := startFakeDaemon(t, c.reply)
		_, _ = control.Exchange(t.Context(), d.site, control.Request{Action: c.action, Args: []string{"local.a"}})
		var got []string
		for len(d.requests) > 0 {
			got = append(got, <-d.requests)
		}
		if strings.Join(got, "") != strings.Join(c.want, "") {
			t.Errorf("%s, %s: %q; want %q", c.action, c.reply, got, c.want)
		}
	}
}
