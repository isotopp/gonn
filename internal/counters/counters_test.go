package counters_test

import (
	"sync"
	"testing"

	"github.com/isotopp/gonn/internal/counters"
)

func TestInboundCountsConcurrentRecords(t *testing.T) {
	var in counters.Inbound
	const workers, each = 8, 1000
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for range each {
				in.Record(counters.TransferAccepted, 10)
				in.Record(counters.TransferRefused, 0)
				in.Record(counters.TransferRejected, 0)
				in.Record(counters.TransferDeferred, 0)
				// An article that is still wanted has no decision yet.
				in.Record(counters.TransferWanted, 99)
				in.OfferDeferred(counters.OfferStoreError)
			}
		})
	}
	wg.Wait()

	got := in.Snapshot()
	const n = workers * each
	if got.Accepted != n || got.Refused != n || got.Rejected != n || got.Deferred != n || got.AcceptedBytes != 10*n {
		t.Fatalf("snapshot = %+v, want %d of each decision and %d accepted bytes", got, n, 10*n)
	}
	if want := [...]int64{counters.OfferInTransfer: 0, counters.OfferAdmissionStopped: 0, counters.OfferStoreError: n}; got.OffersDeferred != want {
		t.Fatalf("deferred offers = %v, want %v", got.OffersDeferred, want)
	}
	if !got.Started.IsZero() || got.Spools != nil || got.Peers != nil {
		t.Fatalf("snapshot filled fields the inbound counters do not own: %+v", got)
	}
}

func TestOutboundCountsEachPeer(t *testing.T) {
	var out counters.Outbound
	const workers, each = 8, 1000
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for range each {
				// Each call looks the peer up again, as delivery does per connection.
				out.ForPeer("north").Record(counters.DeliveryAccepted)
				out.ForPeer("north").Record(counters.DeliveryRefused)
				out.ForPeer("north").Record(counters.DeliveryDeferred)
				// An aborted offer is not a reply, and has a number of its own.
				out.ForPeer("north").Record(counters.DeliveryAborted)
				out.ForPeer("south").Record(counters.DeliveryDeferred)
			}
		})
	}
	wg.Wait()

	const n = workers * each
	if got, want := out.ForPeer("north").Peer("north"), (counters.Peer{Name: "north", Accepted: n, Refused: n, Deferred: n, Aborted: n}); got != want {
		t.Fatalf("north = %+v, want %+v", got, want)
	}
	if got, want := out.ForPeer("south").Peer("south"), (counters.Peer{Name: "south", Deferred: n}); got != want {
		t.Fatalf("south = %+v, want %+v", got, want)
	}
	if out.ForPeer("north") != out.ForPeer("north") {
		t.Fatal("ForPeer returned different counters for the same peer")
	}
	if got := out.ForPeer("west").Peer("west"); got != (counters.Peer{Name: "west"}) {
		t.Fatalf("new peer = %+v, want zero counts", got)
	}
}

func TestRecordDoesNotAllocate(t *testing.T) {
	var in counters.Inbound
	var delivery counters.Delivery
	if allocs := testing.AllocsPerRun(100, func() {
		in.Record(counters.TransferAccepted, 512)
		in.OfferDeferred(counters.OfferInTransfer)
		delivery.Record(counters.DeliveryAccepted)
	}); allocs != 0 {
		t.Fatalf("recording allocated %v times per run", allocs)
	}
}
