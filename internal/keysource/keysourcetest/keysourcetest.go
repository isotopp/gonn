// Package keysourcetest has a server and made keys for tests that fetch
// published keys.
package keysourcetest

import (
	"bytes"
	"crypto/x509"
	"encoding/binary"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"gonn/internal/keysource"
	"gonn/internal/pgpcontrol"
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

// NewKey makes an RSA key of version 4 with the user ID and the size in bits,
// which must be a multiple of 8. It has the form of a key only: nobody can sign
// with it, and it has no signatures.
func NewKey(t testing.TB, userID string, bits int) pgpcontrol.Key {
	t.Helper()
	body := []byte{4, 0, 0, 0, 1, 1}
	body = append(body, number(bytes.Repeat([]byte{0xc5}, bits/8), bits)...)
	body = append(body, number([]byte{1, 0, 1}, 17)...)
	return parse(t, slices.Concat(packet(6, body), packet(13, []byte(userID))))
}

// WithUserID returns a copy of the key with one more user ID.
func WithUserID(t testing.TB, key pgpcontrol.Key, userID string) pgpcontrol.Key {
	t.Helper()
	return parse(t, slices.Concat(key.Data, packet(13, []byte(userID))))
}

// SameFingerprint returns another key with the fingerprint of key, which must be
// in the format of PGP 2 with an exponent of one byte. That fingerprint covers
// the digits of the two numbers, but not where the first ends.
func SameFingerprint(t testing.TB, key pgpcontrol.Key) pgpcontrol.Key {
	t.Helper()
	const header, fixed = 3, 8 // The packet's, and what comes before the numbers.
	body := key.Data[header : header+int(binary.BigEndian.Uint16(key.Data[1:]))]
	size := (int(binary.BigEndian.Uint16(body[fixed:])) + 7) / 8
	modulus, exponent := body[fixed+2:fixed+2+size], body[len(body)-1]
	first, second := modulus[:size-1], []byte{modulus[size-1], exponent}
	other := slices.Concat(body[:fixed], number(first, bitLength(first)), number(second, bitLength(second)))
	return parse(t, slices.Concat(packet(6, other), packet(13, []byte(key.UserIDs[0]))))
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

func number(digits []byte, bits int) []byte {
	return append(binary.BigEndian.AppendUint16(nil, uint16(bits)), digits...)
}

func bitLength(digits []byte) int {
	length := len(digits) * 8
	for mask := byte(0x80); mask != 0 && digits[0]&mask == 0; mask >>= 1 {
		length--
	}
	return length
}
