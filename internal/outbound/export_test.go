package outbound

import "time"

// SetOfferTimeout sets how long an offer waits for its answer. It is for the time before
// delivery starts.
func (s *Service) SetOfferTimeout(wait time.Duration) { s.offerTimeout = wait }
