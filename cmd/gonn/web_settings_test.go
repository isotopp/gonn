package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/site"
)

// The daemon refuses each setting that the web may not change, whatever the page or a
// hand-made request sends, and enters the attempt. Nothing runs, so site.yaml, which
// is not there, is not missed.
func TestTheWebMayNotChangeSomeSettings(t *testing.T) {
	captureLog(t)
	var entered []metadata.JournalEntry
	s := &daemon{site: filepath.Join(t.TempDir(), "missing"), journal: journalFunc(func(_ context.Context, entry metadata.JournalEntry) error {
		entered = append(entered, entry)
		return nil
	})}
	tried := 0
	for _, setting := range site.Settings() {
		if setting.Web == site.WebMay {
			continue
		}
		tried++
		_, err := s.respondToWeb(t.Context(), "kris", control.Request{Action: "config.set", Args: []string{setting.Key, "x"}})
		refusal, ok := err.(*control.Refusal)
		if !ok || !strings.HasPrefix(refusal.Words, "the web may not change "+setting.Key+": ") {
			t.Errorf("%s: %v", setting.Key, err)
		}
	}
	if tried == 0 || len(entered) != tried || entered[0].By != "kris" || entered[0].Error == "" {
		t.Errorf("%d tried; entered %+v", tried, entered)
	}
	// Carried by another action, it is the same change.
	for _, agreed := range [][]string{nil, {"0"}, {"any"}} {
		if err := refuseToWeb("kris", control.Request{Action: "spam.drop", Args: append(agreed, "config.set", "tls.key", "x")}); err == nil {
			t.Errorf("spam.drop %q got past it", agreed)
		}
	}
	// A command may, so it gets as far as the missing site.yaml.
	if err := refuseToWeb(control.ByCommand, control.Request{Action: "config.set", Args: []string{"tls.key", "x"}}); err != nil {
		t.Errorf("a command: %v", err)
	}
}

func TestFaultsThatTheOperatorCanMend(t *testing.T) {
	t.Parallel()
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	listen := func(address string) error {
		listener, err := net.Listen("tcp", address)
		if err == nil {
			listener.Close()
		}
		return err
	}
	_, noFile := os.Open(filepath.Join(t.TempDir(), "gone.yaml"))
	for _, c := range []struct {
		err  error
		want string // Empty for a fault without words.
	}{
		{fmt.Errorf("web: %w", listen(taken.Addr().String())), "gonn cannot listen on " + taken.Addr().String() + ": something else does already"},
		{listen("192.0.2.1:0"), "gonn cannot listen on 192.0.2.1:0: this computer does not have that address"},
		{&net.OpError{Op: "listen", Err: &net.DNSError{Name: "no.example"}}, "gonn cannot listen there: the name no.example has no address"},
		{&net.OpError{Op: "listen", Err: os.NewSyscallError("bind", syscall.EACCES)}, "gonn cannot listen on that address: the system does not allow it"},
		{noFile, "the file gone.yaml is not there"},
		{&fs.PathError{Op: "open", Path: "/x/site.yaml", Err: syscall.EACCES}, "the system does not let gonn use the file site.yaml"},
		{fmt.Errorf("mail: %w", &site.SecretFileError{Setting: "mail.password-file", Err: syscall.ENOENT}), "the file of mail.password-file is not there"},
		{&fs.PathError{Op: "write", Path: "/x/site.yaml", Err: syscall.EIO}, ""},
		{&net.OpError{Op: "dial", Err: syscall.EADDRINUSE}, ""},
		{errors.New("other"), ""},
	} {
		words, ok := siteFault(c.err)
		if ok != (c.want != "") || !strings.Contains(words, c.want) {
			t.Errorf("%v: %q, %v; want %q", c.err, words, ok, c.want)
		}
	}
}

// The text is what gonn config show --sources printed before it also had JSON.
func TestTheTextOfTheSettings(t *testing.T) {
	t.Parallel()
	reply := settingsReply{Settings: []site.State{
		{Key: "sync.interval", Value: "5s", Source: "flag", Description: "not shown"},
		{Key: "mail-complaints-to", Source: "default"},
	}}
	got := reply.Text()
	want := []string{"SETTING VALUE SOURCE", "sync.interval 5s flag", `mail-complaints-to "" default`}
	var lines []string
	for line := range strings.Lines(got) {
		lines = append(lines, strings.Join(strings.Fields(line), " "))
	}
	if !slices.Equal(lines, want) {
		t.Errorf("%q; want %q", lines, want)
	}
}
