// Package keysourcetest has a server and made keys for tests that fetch
// published keys.
package keysourcetest

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"io"
	"log"
	"math/big"
	"math/bits"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/isotopp/gonn/internal/keysource"
	"github.com/isotopp/gonn/internal/pgpcontrol"
)

// Serve starts a TLS server for the sources of keysource with the handlers
// given by address. The Fetcher asks this server only, and trusts it.
func Serve(t testing.TB, handlers map[string]http.HandlerFunc) keysource.Fetcher {
	t.Helper()
	fetcher := keysource.Fetcher{Addresses: map[string]string{}, Roots: x509.NewCertPool()}
	mux := http.NewServeMux()
	server := httptest.NewUnstartedServer(mux)
	server.Config.ErrorLog = log.New(io.Discard, "", 0) // It would log a refused certificate.
	server.StartTLS()
	t.Cleanup(server.Close)
	fetcher.Roots.AddCert(server.Certificate())
	for address, path := range map[string]string{keysource.ISC: "/isc", keysource.Dana: "/dana"} {
		fetcher.Addresses[address] = server.URL + path
		if handler := handlers[address]; handler != nil {
			mux.HandleFunc(path, handler)
		}
	}
	return fetcher
}

// Text is a handler that answers with the keys, with prose between them.
func Text(keys ...pgpcontrol.Key) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		for _, key := range keys {
			_, _ = io.WriteString(w, "  A HIERARCHY\n\n"+string(key.Armor())+"\n____\n\n")
		}
	}
}

// NewKey makes an RSA key of version 4 that has signed its user ID, of 1024 bits
// or more. Its secret part is thrown away.
func NewKey(t testing.TB, userID string, bits int) pgpcontrol.Key {
	t.Helper()
	secret, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatal(err)
	}
	const made = 1_600_000_000
	body := append(binary.BigEndian.AppendUint32([]byte{4}, made), 1)
	body = append(append(body, number(secret.N.Bytes())...), number(big.NewInt(int64(secret.E)).Bytes())...)

	// The signature on the user ID (RFC 4880 §5.2.4): version 4, class 13, RSA with
	// SHA-256, and the time as its only signed part. The issuer is not signed.
	hashed := binary.BigEndian.AppendUint32([]byte{4, 0x13, 1, 8, 0, 6, 5, 2}, made)
	hash := sha256.New()
	hash.Write(slices.Concat([]byte{0x99, byte(len(body) >> 8), byte(len(body))}, body))
	hash.Write(append(binary.BigEndian.AppendUint32([]byte{0xb4}, uint32(len(userID))), userID...))
	hash.Write(binary.BigEndian.AppendUint32(append(slices.Clone(hashed), 4, 0xff), uint32(len(hashed))))
	digest := hash.Sum(nil)
	signed, err := rsa.SignPKCS1v15(nil, secret, crypto.SHA256, digest)
	if err != nil {
		t.Fatal(err)
	}
	id, err := hex.DecodeString(parse(t, slices.Concat(packet(6, body), packet(13, []byte(userID)))).ID)
	if err != nil {
		t.Fatal(err)
	}
	signature := slices.Concat(hashed, []byte{0, 10, 9, 16}, id, digest[:2], number(bytes.TrimLeft(signed, "\x00")))
	return parse(t, slices.Concat(packet(6, body), packet(13, []byte(userID)), packet(2, signature)))
}

// WithUserID returns a copy of the key with one more user ID, which it has not signed.
func WithUserID(t testing.TB, key pgpcontrol.Key, userID string) pgpcontrol.Key {
	t.Helper()
	return parse(t, slices.Concat(key.Data, packet(13, []byte(userID))))
}

// WithoutLastUserID returns an older copy of the key, which lacks the last user ID and
// the signatures on it. The key must have more than one, and no subkeys.
func WithoutLastUserID(t testing.TB, key pgpcontrol.Key) pgpcontrol.Key {
	t.Helper()
	last := key.UserIDs[len(key.UserIDs)-1]
	end := bytes.LastIndex(key.Data, append([]byte{byte(len(last))}, last...))
	if len(key.UserIDs) < 2 || end < 1 {
		t.Fatalf("the key has the user IDs %q", key.UserIDs)
	}
	return parse(t, key.Data[:end-1])
}

// SameFingerprint returns another key with the fingerprint of key, which must be
// in the format of PGP 2 with an exponent of one byte. Its size is another. That fingerprint covers
// the digits of the two numbers, but not where the first ends.
func SameFingerprint(t testing.TB, key pgpcontrol.Key) pgpcontrol.Key {
	t.Helper()
	const header, fixed = 3, 8 // The packet's, and what comes before the numbers.
	body := key.Data[header : header+int(binary.BigEndian.Uint16(key.Data[1:]))]
	size := (int(binary.BigEndian.Uint16(body[fixed:])) + 7) / 8
	modulus, exponent := body[fixed+2:fixed+2+size], body[len(body)-1]
	first, second := modulus[:size-1], []byte{modulus[size-1], exponent}
	other := slices.Concat(body[:fixed], number(first), number(second))
	return parse(t, slices.Concat(packet(6, other), packet(13, []byte(key.UserIDs[0]))))
}

// Unusable returns a copy of the key that gonn refuses to check with, since it
// has the signature on its user ID too often. The key must be in the format of
// PGP 2, with one user ID.
func Unusable(t testing.TB, key pgpcontrol.Key) pgpcontrol.Key {
	t.Helper()
	name := 3 + int(binary.BigEndian.Uint16(key.Data[1:]))
	signatures := name + 2 + int(key.Data[name+1])
	other := parse(t, slices.Concat(key.Data[:signatures], bytes.Repeat(key.Data[signatures:], 501)))
	if other.Unusable() == nil {
		t.Fatal("gonn can use the made key")
	}
	return other
}

func parse(t testing.TB, data []byte) pgpcontrol.Key {
	t.Helper()
	keys, err := pgpcontrol.ParseKeyring(data)
	if err != nil || len(keys) != 1 {
		t.Fatalf("the made key: %d keys, %v", len(keys), err)
	}
	return keys[0]
}

// packet is a packet of the old format with a length of two bytes.
func packet(tag byte, body []byte) []byte {
	return append([]byte{0x80 | tag<<2 | 1, byte(len(body) >> 8), byte(len(body))}, body...)
}

// number writes digits, which start with one that is not 0, as in RFC 4880 §3.2.
func number(digits []byte) []byte {
	length := len(digits)*8 - bits.LeadingZeros8(digits[0])
	return append(binary.BigEndian.AppendUint16(nil, uint16(length)), digits...)
}
