package main

import (
	"testing"

	"github.com/isotopp/gonn/internal/site"
)

// Only an interface with charts, on an open web port, needs the history.
func TestShowsMetrics(t *testing.T) {
	for _, c := range []struct {
		web  site.WebSettings
		want bool
	}{
		{site.WebSettings{}, false},
		{site.WebSettings{Peers: true}, false},
		{site.WebSettings{Enabled: true, Readers: true}, false},
		{site.WebSettings{Admin: true}, false},
		{site.WebSettings{Enabled: true, Peers: true}, true},
		{site.WebSettings{Enabled: true, Admin: true}, true},
	} {
		if got := showsMetrics(c.web); got != c.want {
			t.Errorf("%+v: %v, want %v", c.web, got, c.want)
		}
	}
}
