package main

import (
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"testing"
	"time"
)

// The chain is as good as its shortest certificate. One that cannot be read does not
// hide the others.
func TestTheFirstEndOfAChain(t *testing.T) {
	t.Parallel()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	soon := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	chain := &tls.Certificate{}
	for _, ends := range []time.Time{soon.AddDate(0, 1, 0), soon, soon.AddDate(5, 0, 0)} {
		template := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: ends}
		der, err := x509.CreateCertificate(nil, template, template, public, private)
		if err != nil {
			t.Fatal(err)
		}
		chain.Certificate = append(chain.Certificate, der)
	}
	chain.Certificate = append(chain.Certificate, []byte("damaged"))
	if got := firstEnd(chain); !got.Equal(soon) {
		t.Errorf("the chain ends on %s; want %s", got, soon)
	}
}
