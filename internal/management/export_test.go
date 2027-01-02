package management

import (
	"net"
	"net/http"

	"github.com/isotopp/gonn/internal/counters"
)

// WrapListener puts wrap around the listener that the change has opened.
func (c *Change) WrapListener(wrap func(net.Listener) net.Listener) {
	c.next.listener = wrap(c.next.listener)
}

// WebApps are the requests of the apps, by counters.WebApp and counters.WebResult.
func (s *Service) WebApps() [len(counters.WebApps)][len(counters.WebResults)]int64 {
	return s.webApps.Snapshot()
}

// CountRequests is countRequests.
func (s *Service) CountRequests(w http.ResponseWriter, r *http.Request, handler http.Handler) {
	s.countRequests(w, r, handler)
}
