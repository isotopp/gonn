package pgpcontrol

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	deKey   = "5BB05288BF55194F667DC2AE16262825"
	big8Key = "8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7"

	goodSig   = "[GNUPG:] GOODSIG 7536EAB5D3033C99 <moderator@dana.de>\n"
	validSig  = "[GNUPG:] VALIDSIG " + deKey + " 2026-06-18 1781760789 0 3 0 1 1 01 " + deKey + "\n"
	expKeySig = "[GNUPG:] EXPKEYSIG 7536EAB5D3033C99 x\n"
	// expiredKey is what GnuPG lists of a key that is past its date.
	expiredKey = "pub:e:1024:1:7536EAB5D3033C99:832377600:1000000000:::::sc:\nfpr:::::::::" + deKey + ":\n"
	noPubkey   = "[GNUPG:] ERRSIG C25D3AD3B88DA9C1 1 8 01 1696968002 9\n[GNUPG:] NO_PUBKEY C25D3AD3B88DA9C1\n"
)

// TestMain makes the test binary a stand-in for gpg when it is run like one.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "--homedir" {
		os.Exit(standIn(filepath.Dir(os.Args[0])))
	}
	os.Exit(m.Run())
}

// standIn does what the files in its directory say: it writes stdout and
// stderr, and ends with the length of the file exit as its exit code. With a
// file hang or flood it does that instead, and with record it first writes
// down what it was given. It answers a question for keys with the file list.
func standIn(dir string) int {
	read := func(name string) []byte {
		data, _ := os.ReadFile(filepath.Join(dir, name))
		return data
	}
	switch {
	case read("hang") != nil:
		_ = os.WriteFile(filepath.Join(dir, "pid"), fmt.Append(nil, os.Getpid()), 0o600)
		time.Sleep(time.Minute)
	case read("flood") != nil:
		for {
			if _, err := os.Stdout.Write(bytes.Repeat([]byte("[GNUPG:] \n"), 1000)); err != nil {
				return 0
			}
		}
	case read("record") != nil:
		text, _ := io.ReadAll(os.Stdin)
		armor, _ := io.ReadAll(os.NewFile(3, "signature"))
		for name, data := range map[string][]byte{"text": text, "armor": armor,
			"args": []byte(strings.Join(os.Args[1:], "\n")), "env": []byte(strings.Join(os.Environ(), "\n"))} {
			_ = os.WriteFile(filepath.Join(dir, name), data, 0o600)
		}
	}
	if slices.Contains(os.Args, "--list-keys") {
		_, _ = os.Stdout.Write(read("list"))
		return 0
	}
	_, _ = os.Stdout.Write(read("stdout"))
	_, _ = os.Stderr.Write(read("stderr"))
	return len(read("exit"))
}

// newStandIn returns a stand-in with the given files, and its directory.
func newStandIn(t *testing.T, files map[string]string) (Program, string) {
	t.Helper()
	dir := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "gpg")
	if err := os.Symlink(self, path); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return Program{Path: path}, dir
}

// emptyFile returns the path of an empty file, which will do as a keyring.
func emptyFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "keys.gpg")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOutcomes(t *testing.T) {
	t.Parallel()
	keyring := emptyFile(t)
	for _, test := range []struct {
		name, stdout, stderr string
		exitCode             int
		want                 Outcome
		reason               string
	}{
		{"good", goodSig + validSig, "gpg: WARNING: digest algorithm MD5 is deprecated\n", 0, Good, ""},
		{"bad", "[GNUPG:] BADSIG 7536EAB5D3033C99 <moderator@dana.de>\n", "", 1, Bad, "does not fit"},
		{"unknown key", noPubkey, "gpg: Can't check signature: public key not found\n", 2, UnknownKey, "no key C25D3AD3B88DA9C1"},
		{"damaged keyring", noPubkey, "gpg: keydb_search failed: invalid packet\n", 2, Unchecked, "keyring is damaged"},
		{"wrong checksum", "[GNUPG:] NODATA 4\n", "gpg: no signature found\n", 2, Bad, "can be read"},
		// GnuPG 1.4.23 ends with 0 and VALIDSIG for a revoked and an expired key.
		{"revoked key", "[GNUPG:] REVKEYSIG 7536EAB5D3033C99 x\n" + validSig, "", 0, Bad, "revoked"},
		{"expired key", "[GNUPG:] EXPKEYSIG 7536EAB5D3033C99 x\n" + validSig, "", 0, Good, ""},
		{"expired key that is revoked", expKeySig + validSig, "", 0, Bad, "the key is revoked"},
		{"expired key that is not listed", expKeySig + validSig, "", 0, Unchecked, "does not list the key"},
		{"expired key, altered article", "[GNUPG:] KEYEXPIRED 1640991600\n[GNUPG:] BADSIG 7536EAB5D3033C99 x\n", "", 1, Bad, "does not fit"},
		{"expired key and a second signature", "[GNUPG:] EXPKEYSIG 7536EAB5D3033C99 x\n" + validSig + goodSig + validSig, "", 0, Unchecked, "not understood"},
		{"expired signature", "[GNUPG:] EXPSIG 7536EAB5D3033C99 x\n" + validSig, "", 1, Bad, "signature is past its date"},
		{"algorithm not supported", "[GNUPG:] ERRSIG 7536EAB5D3033C99 1 1 01 1782544708 5\n", "", 2, Unchecked, "exit code 2"},
		{"good with another exit code", goodSig + validSig, "", 2, Unchecked, "exit code 2"},
		{"two signatures", goodSig + validSig + goodSig + validSig, "", 0, Unchecked, "not understood"},
		{"no VALIDSIG", goodSig, "", 0, Unchecked, "not understood"},
		{"no GOODSIG", validSig, "", 0, Unchecked, "not understood"},
		{"signature of a key", goodSig + strings.Replace(validSig, " 01 ", " 10 ", 1), "", 0, Unchecked, "not understood"},
		{"no time", goodSig + strings.Replace(validSig, "1781760789", "20260618T073309", 1), "", 0, Unchecked, "not understood"},
		{"short fingerprint", goodSig + strings.ReplaceAll(validSig, deKey, "D3033C99"), "", 0, Unchecked, "not understood"},
		{"status lines on standard error", "", goodSig + validSig, 0, Unchecked, "not understood"},
		{"another program", "", "unknown option\x1b --homedir\nusage", 1, Unchecked, "exit code 1: unknown option? --homedir"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			list := map[string]string{"expired key": expiredKey, "expired key that is revoked": strings.Replace(expiredKey, ":e:", ":r:", 1)}
			program, _ := newStandIn(t, map[string]string{"stdout": test.stdout, "stderr": test.stderr, "list": list[test.name],
				"exit": strings.Repeat("x", test.exitCode)})
			got := program.Check(t.Context(), keyring, article(t, "de-newgroup"))
			if got.Outcome != test.want || !strings.Contains(got.Reason, test.reason) || (got.Reason == "") != (test.want == Good) || got.Temporary {
				t.Errorf("result %+v, want %s with %q", got, test.want, test.reason)
			}
			var fingerprint string
			var signedAt time.Time
			if test.want == Good {
				fingerprint, signedAt = deKey, time.Date(2026, 6, 18, 5, 33, 9, 0, time.UTC)
			}
			if want := test.name == "expired key"; got.KeyExpired != want {
				t.Errorf("the key is past its date: %v, want %v", got.KeyExpired, want)
			}
			if got.Fingerprint != fingerprint || !got.SignedAt.Equal(signedAt) {
				t.Errorf("signed by %q at %s", got.Fingerprint, got.SignedAt)
			}
		})
	}
}

func TestWhatTheProgramGets(t *testing.T) {
	t.Parallel()
	program, dir := newStandIn(t, map[string]string{"record": "x", "stdout": goodSig + validSig})
	keyring := emptyFile(t)
	if got := program.Check(t.Context(), keyring, article(t, "de-checkgroups")); got.Outcome != Good {
		t.Fatalf("result %+v", got)
	}
	for name, want := range map[string]string{
		"text":  string(testdata(t, "de-checkgroups.signed")),
		"armor": string(testdata(t, "de-checkgroups.sig")),
		"env":   "LC_ALL=C",
		"args": strings.Join([]string{"--homedir", noHome, "--no-options", "--batch", "--no-tty", "--quiet",
			"--allow-weak-digest-algos", "--status-fd", "1", "--no-default-keyring", "--keyring", keyring,
			"--secret-keyring", os.DevNull, "--trust-model", "always", "--enable-special-filenames",
			"--verify", "--", "-&3", "-"}, "\n"),
	} {
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != want {
			t.Errorf("%s: %q, %v\nwant %q", name, got, err, want)
		}
	}
}

func TestProgramIsStopped(t *testing.T) {
	t.Parallel()
	keyring := emptyFile(t)
	program, dir := newStandIn(t, map[string]string{"hang": "x"})
	limited := program
	limited.TimeLimit = 50 * time.Millisecond
	if got := limited.Check(t.Context(), keyring, article(t, "de-newgroup")); got.Outcome != Unchecked || !strings.Contains(got.Reason, "longer than 50ms") || got.Temporary || !got.Unfinished {
		t.Errorf("after the time limit: %+v", got)
	}

	// The program is gone, and not a zombie, when Check returns.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_ = os.Remove(filepath.Join(dir, "pid"))
	go func() {
		for ctx.Err() == nil {
			if data, _ := os.ReadFile(filepath.Join(dir, "pid")); len(data) > 0 {
				cancel()
			}
			time.Sleep(time.Millisecond)
		}
	}()
	if got := program.Check(ctx, keyring, article(t, "de-newgroup")); got.Outcome != Unchecked || got.Reason != context.Canceled.Error() || !got.Temporary || got.Unfinished {
		t.Errorf("after the end of the context: %+v", got)
	}
	pid, err := os.ReadFile(filepath.Join(dir, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("kill", "-0", string(pid)).Run(); err == nil {
		t.Errorf("process %s is still there", pid)
	}
}

func TestProgramCannotRun(t *testing.T) {
	t.Parallel()
	keyring := emptyFile(t)
	signed := article(t, "de-newgroup")
	flood, _ := newStandIn(t, map[string]string{"flood": "x"})
	good, _ := newStandIn(t, map[string]string{"stdout": goodSig + validSig})
	for _, test := range []struct {
		name    string
		program Program
		keyring string
		want    string
		lasting bool
	}{
		{"too much output", flood, keyring, "wrote too much", true},
		{"missing program", Program{Path: filepath.Join(t.TempDir(), "gpg1")}, keyring, "no such file", false},
		{"program not in PATH", Program{Path: "gonn-has-no-such-gpg"}, keyring, "not found in $PATH", false},
		{"not executable", Program{Path: keyring}, keyring, "permission denied", false},
		{"no program set", Program{}, keyring, "no program is set", true},
		{"missing keyring", good, filepath.Join(t.TempDir(), "keys.gpg"), "no such file", false},
	} {
		if got := test.program.Check(t.Context(), test.keyring, signed); got.Outcome != Unchecked || !strings.Contains(got.Reason, test.want) || got.Temporary == test.lasting || got.Unfinished {
			t.Errorf("%s: %+v, want %q, lasting %v", test.name, got, test.want, test.lasting)
		}
	}
	// What the article alone shows needs no program.
	for old, want := range map[string]Outcome{"X-PGP-Sig:": Unsigned, "Control:": Bad, "Date:": Unchecked} {
		raw := bytes.Replace(signed, []byte("\r\n"+old), []byte("\r\nX-"+old), 1)
		if got := (Program{}).Check(t.Context(), keyring, raw); got.Outcome != want || got.Reason == "no program is set" {
			t.Errorf("without %s %+v, want %s", old, got, want)
		}
	}
}

// realProgram returns the GnuPG 1.4 that GONN_TEST_GPG1 names, or gpg1 in
// PATH, and skips the test without one.
func realProgram(t *testing.T) Program {
	t.Helper()
	path := os.Getenv("GONN_TEST_GPG1")
	if path == "" {
		var err error
		if path, err = exec.LookPath("gpg1"); err != nil {
			t.Skip("no gpg1 in PATH, and GONN_TEST_GPG1 is not set")
		}
	}
	return Program{Path: path}
}

func TestRealProgram(t *testing.T) {
	t.Parallel()
	program := realProgram(t)
	home := t.TempDir()
	keys := append(testdata(t, "de.asc"), testdata(t, "big8.asc")...)
	imported, err := program.run(t.Context(), home, keys, nil, "--allow-non-selfsigned-uid", "--import")
	if err != nil || imported.exitCode != 0 {
		t.Fatalf("import: %+v, %v", imported, err)
	}
	keyring := filepath.Join(home, "pubring.gpg")
	if err := os.Chmod(keyring, 0o400); err != nil {
		t.Fatal(err)
	}
	before := files(t, home)

	for _, test := range []struct {
		name, old, new string
		want           Outcome
		key            string
		signedAt       int64
	}{
		{"big8-newgroup", "", "", Good, big8Key, 1696968002},
		{"big8-newgroup-old-key", "", "", UnknownKey, "", 0},
		{"de-newgroup", "", "", Good, deKey, 1781760789},
		{"de-rmgroup", "", "", Good, deKey, 1782544708},
		{"de-checkgroups", "", "", Good, deKey, 1796414032},
		// Not signed, so of no weight.
		{"de-newgroup", "Lines: 40", "Lines: 41", Good, deKey, 1781760789},
		{"de-newgroup", "Control: newgroup de.comp", "Control: newgroup de.camp", Bad, "", 0},
		{"de-newgroup", "Date: Thu, 18 Jun", "Date: Fri, 19 Jun", Bad, "", 0},
		{"big8-newgroup", "Message-ID: <cmsg", "Message-ID: <dmsg", Bad, "", 0},
		{"de-checkgroups", "de.comp.lang.c\t", "de.comp.lang.d\t", Bad, "", 0},
		{"de-newgroup", "n6Gfi", "n6Gfj", Bad, "", 0},
		{"de-newgroup", "=fmBC", "=fmBD", Bad, "", 0},
	} {
		raw := article(t, test.name)
		if !bytes.Contains(raw, []byte(test.old)) {
			t.Fatalf("%q is not in %s", test.old, test.name)
		}
		start := time.Now()
		got := program.Check(t.Context(), keyring, bytes.Replace(raw, []byte(test.old), []byte(test.new), 1))
		t.Logf("%-21s %-9q %s, %s %s %s (%s)", test.name, test.new, got.Outcome, got.Fingerprint,
			got.SignedAt.Format(time.RFC3339), got.Reason, time.Since(start).Round(100*time.Microsecond))
		if got.Outcome != test.want || got.Fingerprint != test.key || test.want == Good && got.SignedAt.Unix() != test.signedAt {
			t.Errorf("%s with %q: %+v, want %s", test.name, test.new, got, test.want)
		}
	}
	if after := files(t, home); !slices.Equal(before, after) {
		t.Errorf("the checks changed the files: %v, before %v", after, before)
	}

	damaged := filepath.Join(t.TempDir(), "keys.gpg")
	if err := os.WriteFile(damaged, bytes.Repeat([]byte("no key "), 100), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := program.Check(t.Context(), damaged, article(t, "de-newgroup")); got.Outcome != Unchecked {
		t.Errorf("damaged keyring: %+v", got)
	}
	if _, err := os.Stat(noHome); err == nil {
		t.Errorf("%s exists", noHome)
	}
}

// files lists the files below dir with their sizes and times.
func files(t *testing.T, dir string) (list []string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		list = append(list, fmt.Sprint(entry.Name(), info.Size(), info.ModTime()))
	}
	return list
}
