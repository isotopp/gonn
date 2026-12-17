package site

import (
	"fmt"
	"strings"
	"testing"
)

func TestTrustedProxiesAreAddressesAndNetworks(t *testing.T) {
	for text, want := range map[string]string{
		"":                                  "[]",
		"10.0.0.1":                          "[10.0.0.1/32]",
		" 10.1.2.3/8 ,2001:db8::1,fd00::/8": "[10.0.0.0/8 2001:db8::1/128 fd00::/8]",
		"::ffff:10.0.0.1":                   "[10.0.0.1/32]",
	} {
		proxies, err := ParseProxies(text)
		if got := fmt.Sprint(proxies); err != nil || got != want {
			t.Errorf("ParseProxies(%q) = %s, %v; want %s", text, got, err, want)
		}
	}
	// A network of all addresses would let each client choose its own.
	for _, text := range []string{"proxy.example", "10.0.0.1,", "10.0.0.0/33", "0.0.0.0/0", "::/0", "fe80::1%en0", "::ffff:10.0.0.0/104", "10.0.0.1 10.0.0.2"} {
		cfg := defaultConfig()
		err := cfg.Set("web.trusted-proxies", text)
		if err == nil || !strings.HasPrefix(err.Error(), "web.trusted-proxies must") {
			t.Errorf("trusted proxies %q: %v; want them refused", text, err)
		}
		cfg.Web.TrustedProxies = text
		if err := cfg.Validate(); err == nil {
			t.Errorf("site.yaml with trusted proxies %q accepted", text)
		}
	}
}
