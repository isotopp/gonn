package password_test

import (
	"sync/atomic"
	"testing"

	"gonn/internal/password"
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
