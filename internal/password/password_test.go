package password_test

import (
	"sync/atomic"
	"testing"

	"github.com/isotopp/gonn/internal/password"
)

func TestVerifyCallsTheHookOncePerHash(t *testing.T) {
	verifier, err := password.Hash("right")
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int64
	password.SetVerifyHook(func() { calls.Add(1) })
	t.Cleanup(func() { password.SetVerifyHook(nil) })

	if !password.Verify(verifier, "right") || password.Verify(verifier, "wrong") {
		t.Fatal("Verify gave the wrong answer with a hook set")
	}
	if n := calls.Load(); n != 2 {
		t.Fatalf("hook called %d times for two hashes; want 2", n)
	}
	// A secret or verifier that cannot be checked costs no hash.
	password.Verify(verifier, "")
	password.Verify("not a verifier", "right")
	if n := calls.Load(); n != 2 {
		t.Fatalf("hook called %d times; want no call without a hash", n)
	}
	password.SetVerifyHook(nil)
	password.Verify(verifier, "right")
	if n := calls.Load(); n != 2 {
		t.Fatalf("hook called after it was removed")
	}
}

func TestCheckLoginCostsOneHashWhetherOrNotTheAccountCanLogIn(t *testing.T) {
	verifier, err := password.Hash("right")
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int64
	password.SetVerifyHook(func() { calls.Add(1) })
	t.Cleanup(func() { password.SetVerifyHook(nil) })

	for _, attempt := range []struct {
		name     string
		verifier string
		usable   bool
		secret   string
		want     bool
	}{
		{"right password", verifier, true, "right", true},
		{"wrong password", verifier, true, "wrong", false},
		{"unknown name", "", false, "right", false},
		// A disabled account's own verifier is not used, so even its
		// right password fails.
		{"disabled account", verifier, false, "right", false},
		// The dummy verifier is not derived from any secret.
		{"unknown name, empty verifier", "", false, "", false},
	} {
		before := calls.Load()
		if got := password.CheckLogin(attempt.verifier, attempt.usable, attempt.secret); got != attempt.want {
			t.Errorf("%s: CheckLogin = %v; want %v", attempt.name, got, attempt.want)
		}
		hashes := calls.Load() - before
		wantHashes := int64(1)
		if attempt.secret == "" {
			wantHashes = 0
		}
		if hashes != wantHashes {
			t.Errorf("%s: %d hashes; want %d", attempt.name, hashes, wantHashes)
		}
	}
}

func TestCheckLoginRefusesAnInvalidSecretWithoutAHashForEveryName(t *testing.T) {
	verifier, err := password.Hash("right")
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int64
	password.SetVerifyHook(func() { calls.Add(1) })
	t.Cleanup(func() { password.SetVerifyHook(nil) })
	for _, secret := range []string{"", "a\nb", "a\x00b", string([]byte{0xff})} {
		if password.CheckLogin(verifier, true, secret) || password.CheckLogin("", false, secret) {
			t.Fatalf("CheckLogin accepted the invalid secret %q", secret)
		}
	}
	if n := calls.Load(); n != 0 {
		t.Fatalf("%d hashes for invalid secrets; want none on any name", n)
	}
}
