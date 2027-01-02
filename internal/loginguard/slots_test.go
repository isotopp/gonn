package loginguard_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/isotopp/gonn/internal/loginguard"
)

// Whoever waits is served in turn by network, and within one by arrival.
func TestSlotsGoToTheNetworksInTurn(t *testing.T) {
	slots := loginguard.NewSlots(1)
	type waiting struct {
		who   string
		place *loginguard.Place
	}
	holder := slots.Join(addr("203.0.113.1"))
	<-holder.Ready()
	var line []waiting
	join := func(address string, n int) {
		for i := range n {
			line = append(line, waiting{fmt.Sprintf("%s #%d", address, i+1), slots.Join(addr(address))})
		}
	}
	join("192.0.2.1", 4)
	join("2001:db8:1:1::1", 1)
	join("2001:db8:1:2::1", 1) // The same /48.
	join("192.0.2.2", 1)
	join("::ffff:192.0.2.2", 1) // The same address.
	join("2001:db8:2::1", 1)
	line[1].place.Leave() // Gave up.
	line = slices.Delete(line, 1, 2)

	var order []string
	for current := holder; ; {
		current.Leave()
		current.Leave() // Again, which frees nothing.
		next := slices.IndexFunc(line, func(w waiting) bool {
			select {
			case <-w.place.Ready():
				return true
			default:
				return false
			}
		})
		if next < 0 {
			break
		}
		order = append(order, line[next].who)
		current = line[next].place
		line = slices.Delete(line, next, next+1)
	}
	want := []string{
		"192.0.2.1 #1", "2001:db8:1:1::1 #1", "192.0.2.2 #1", "2001:db8:2::1 #1",
		"192.0.2.1 #3", "2001:db8:1:2::1 #1", "::ffff:192.0.2.2 #1",
		"192.0.2.1 #4",
	}
	if !slices.Equal(order, want) {
		t.Errorf("served:\n%q\nwant:\n%q", order, want)
	}
	// All are gone, so the slot is free.
	select {
	case <-slots.Join(addr("192.0.2.9")).Ready():
	default:
		t.Error("the slot is still taken")
	}
}
