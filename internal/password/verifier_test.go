package password_test

import (
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/password"
)

// knownSecret and knownVerifier are a known-answer vector computed outside
// this package, with the reference implementation's command-line tool
// (phc-winner-argon2) and cross-checked with OpenSSL's ARGON2ID KDF:
//
//	printf '%s' 'correct horse battery staple' |
//	    argon2 'gonn-test-salt16' -id -t 3 -m 16 -p 1 -l 32
//	openssl kdf -keylen 32 -kdfopt pass:'correct horse battery staple' \
//	    -kdfopt salt:gonn-test-salt16 -kdfopt iter:3 -kdfopt memcost:65536 \
//	    -kdfopt lanes:1 -kdfopt threads:1 ARGON2ID
//
// Both give the hash 325730077b3ef85a…ca6ad54b9b3dc5fa; the argon2 tool
// prints it in the encoded form below.
const (
	knownSecret   = "correct horse battery staple"
	knownVerifier = "$argon2id$v=19$m=65536,t=3,p=1$Z29ubi10ZXN0LXNhbHQxNg$MlcwB3s++FqqtzXiN2nHD9UCE2TqiuykymrVS5s9xfo"
)

func TestVerifyAcceptsAVerifierMadeByTheReferenceImplementation(t *testing.T) {
	if err := password.ValidateVerifier(knownVerifier); err != nil {
		t.Fatalf("ValidateVerifier refused the reference verifier: %v", err)
	}
	if !password.Verify(knownVerifier, knownSecret) {
		t.Fatal("Verify refused the reference vector's secret")
	}
	if password.Verify(knownVerifier, knownSecret+".") {
		t.Fatal("Verify accepted a different secret for the reference vector")
	}
}

func TestHashMakesAVerifierThatVerifiesOnlyItsSecret(t *testing.T) {
	first, err := password.Hash("right")
	if err != nil {
		t.Fatal(err)
	}
	if err := password.ValidateVerifier(first); err != nil {
		t.Fatalf("ValidateVerifier refused a verifier Hash made: %v", err)
	}
	if !strings.HasPrefix(first, "$argon2id$v=19$m=65536,t=3,p=1$") {
		t.Fatalf("verifier %q does not carry the expected parameters", first)
	}
	if !password.Verify(first, "right") {
		t.Fatal("Verify refused the secret the verifier was made from")
	}
	for _, wrong := range []string{"wrong", "Right", "right ", "righ"} {
		if password.Verify(first, wrong) {
			t.Errorf("Verify accepted the wrong secret %q", wrong)
		}
	}
	second, err := password.Hash("right")
	if err != nil {
		t.Fatal(err)
	}
	if second == first {
		t.Fatal("two hashes of one secret are equal; the salt is not random")
	}
	if !password.Verify(second, "right") {
		t.Fatal("Verify refused the second verifier's secret")
	}
}

func TestHashRefusesASecretThatValidateSecretRefuses(t *testing.T) {
	for _, secret := range []string{"", "a\rb", "a\nb", "a\x00b", string([]byte{'a', 0xff}), strings.Repeat("x", password.MaxLength+1)} {
		if verifier, err := password.Hash(secret); err == nil {
			t.Errorf("Hash(%.20q) = %q; want an error", secret, verifier)
		}
	}
}

func TestValidateSecretBounds(t *testing.T) {
	for _, secret := range []string{"x", " ", "pässwörd", "tab\tinside", strings.Repeat("x", password.MaxLength)} {
		if err := password.ValidateSecret(secret); err != nil {
			t.Errorf("ValidateSecret(%.20q) = %v; want nil", secret, err)
		}
	}
	for _, secret := range []string{"", "\r", "\n", "a\x00", string([]byte{0xc3}), strings.Repeat("x", password.MaxLength+1)} {
		if password.ValidateSecret(secret) == nil {
			t.Errorf("ValidateSecret(%.20q) = nil; want an error", secret)
		}
	}
}

// TestMalformedVerifiersAreRefused covers each kind of malformation the
// parser tells apart: the parameter prefix, the length of the two fields,
// and the encoding of the salt and of the hash. Each case changes one thing
// in the reference verifier.
func TestMalformedVerifiersAreRefused(t *testing.T) {
	const (
		prefix = "$argon2id$v=19$m=65536,t=3,p=1$"
		salt   = "Z29ubi10ZXN0LXNhbHQxNg"
		hash   = "MlcwB3s++FqqtzXiN2nHD9UCE2TqiuykymrVS5s9xfo"
	)
	if prefix+salt+"$"+hash != knownVerifier {
		t.Fatal("the parts do not make up the reference verifier")
	}
	for _, c := range []struct {
		name, verifier, kind string
	}{
		{"empty", "", "format"},
		{"plain text", knownSecret, "format"},
		{"argon2i", "$argon2i$v=19$m=65536,t=3,p=1$" + salt + "$" + hash, "format"},
		{"older version", "$argon2id$v=16$m=65536,t=3,p=1$" + salt + "$" + hash, "format"},
		{"other memory", "$argon2id$v=19$m=32768,t=3,p=1$" + salt + "$" + hash, "format"},
		{"other iterations", "$argon2id$v=19$m=65536,t=2,p=1$" + salt + "$" + hash, "format"},
		{"other parallelism", "$argon2id$v=19$m=65536,t=3,p=4$" + salt + "$" + hash, "format"},
		{"leading space", " " + knownVerifier, "format"},
		{"no hash field", prefix + salt, "length"},
		{"empty fields", prefix + "$", "length"},
		{"short salt", prefix + salt[1:] + "$" + hash, "length"},
		{"long salt", prefix + salt + "A$" + hash, "length"},
		{"short hash", prefix + salt + "$" + hash[1:], "length"},
		{"long hash", prefix + salt + "$" + hash + "A", "length"},
		{"padded hash", prefix + salt + "$" + hash + "=", "length"},
		{"trailing field", knownVerifier + "$", "length"},
		{"fields swapped", prefix + hash + "$" + salt, "length"},
		{"salt not base64", prefix + "*" + salt[1:] + "$" + hash, "salt"},
		{"salt in URL alphabet", prefix + "_" + salt[1:] + "$" + hash, "salt"},
		// RawStdEncoding.Strict refuses non-zero unused bits in the last
		// character, so a verifier has one spelling only.
		{"salt not canonical", prefix + salt[:len(salt)-1] + "h" + "$" + hash, "salt"},
		{"hash not base64", prefix + salt + "$" + "*" + hash[1:], "hash"},
		{"hash in URL alphabet", prefix + salt + "$" + strings.ReplaceAll(hash, "+", "-"), "hash"},
		{"hash not canonical", prefix + salt + "$" + hash[:len(hash)-1] + "p", "hash"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := password.ValidateVerifier(c.verifier)
			if err == nil {
				t.Fatalf("ValidateVerifier(%q) = nil; want an error", c.verifier)
			}
			if !strings.Contains(err.Error(), c.kind) {
				t.Errorf("ValidateVerifier(%q) = %v; want an error about the %s", c.verifier, err, c.kind)
			}
			if password.Verify(c.verifier, knownSecret) {
				t.Errorf("Verify accepted the malformed verifier %q", c.verifier)
			}
		})
	}
}

func TestValidUsername(t *testing.T) {
	for _, name := range []string{"a", "feed", "news@example.org", "!~", strings.Repeat("u", 255)} {
		if !password.ValidUsername(name) {
			t.Errorf("ValidUsername(%.20q) = false; want true", name)
		}
	}
	for _, name := range []string{"", "with space", "colon:name", "tab\t", "line\n", "nul\x00", "del\x7f", "ümlaut", strings.Repeat("u", 256)} {
		if password.ValidUsername(name) {
			t.Errorf("ValidUsername(%.20q) = true; want false", name)
		}
	}
}
