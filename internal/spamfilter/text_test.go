package spamfilter

import "testing"

func TestTextIsDecodedOnce(t *testing.T) {
	s := subject{Article: posted(t, "local.test", "Hello\r\n> quoted\r\n")}
	for range 2 {
		if got := s.text(); got != "Hello\n> quoted\n" {
			t.Errorf("%q", got)
		}
		s.Raw = nil
	}
}
