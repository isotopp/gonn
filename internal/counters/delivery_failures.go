package counters

import (
	"sync"
	"time"
)

// DeliveryStep is where a connection to a downstream failed.
type DeliveryStep uint8

const (
	// StepConnect is all that comes before the login: the name, the connection, TLS and
	// the greeting.
	StepConnect DeliveryStep = iota
	// StepLogin includes a legacy peer that takes no feed from the address of the site.
	StepLogin
	// StepNegotiate asks for streaming.
	StepNegotiate
	// StepSession offers articles, and StepTimeout is an offer that got no answer in time.
	StepSession
	StepTimeout
	deliverySteps
)

// DeliverySteps lists the steps in the order they are reported.
var DeliverySteps = [deliverySteps]DeliveryStep{StepConnect, StepLogin, StepNegotiate, StepSession, StepTimeout}

// String is the label of the step.
func (s DeliveryStep) String() string {
	return [deliverySteps]string{"connect", "login", "negotiate", "session", "timeout"}[s]
}

// DropReason is why an article left a downstream's queue without having been offered to the
// end.
type DropReason uint8

const (
	// DroppedExpired was older than the queue window, and DroppedOverwritten had no body
	// any more.
	DroppedExpired DropReason = iota
	DroppedOverwritten
	// DroppedMalformed cannot be forwarded as it is.
	DroppedMalformed
	// DroppedWithdrawn was cancelled or superseded, which is no loss.
	DroppedWithdrawn
	dropReasons
)

// DropReasons lists the reasons in the order they are reported.
var DropReasons = [dropReasons]DropReason{DroppedExpired, DroppedOverwritten, DroppedMalformed, DroppedWithdrawn}

// String is the label of the reason.
func (r DropReason) String() string {
	return [dropReasons]string{"expired", "overwritten", "malformed", "withdrawn"}[r]
}

// Lost reports whether the downstream should have got the article.
func (r DropReason) Lost() bool { return r != DroppedWithdrawn }

// DeliveryFailure is the latest failure of a connection to a downstream.
type DeliveryFailure struct {
	At   time.Time
	Step DeliveryStep
	Text string
	// Over is whether the downstream has answered offers since.
	Over bool
}

// lastFailure keeps the latest failure. The zero value is ready to use.
type lastFailure struct {
	mu       sync.Mutex
	failure  *DeliveryFailure
	answered int64 // How many offers were answered then.
}

// Dropped counts articles that left the queue without a delivery.
func (c *Delivery) Dropped(reason DropReason, articles int) { c.dropped[reason].Add(int64(articles)) }

// Failed counts a connection that failed, and keeps why.
func (c *Delivery) Failed(step DeliveryStep, err error, at time.Time) {
	c.failures[step].Add(1)
	c.last.mu.Lock()
	defer c.last.mu.Unlock()
	c.last.failure = &DeliveryFailure{At: at, Step: step, Text: err.Error()}
	c.last.answered = c.Answered()
}

// Answered is how many offers the downstream has answered to the end.
func (c *Delivery) Answered() int64 {
	return c.accepted.Load() + c.refused.Load() + c.deferred.Load()
}

// LastFailure returns the latest failure since the start, or nil.
func (c *Delivery) LastFailure() *DeliveryFailure {
	c.last.mu.Lock()
	defer c.last.mu.Unlock()
	if c.last.failure == nil {
		return nil
	}
	failure := *c.last.failure
	failure.Over = c.Answered() > c.last.answered
	return &failure
}
