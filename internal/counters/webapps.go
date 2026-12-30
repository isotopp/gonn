package counters

import "sync/atomic"

// WebApp is an app of the web interface whose requests are counted together. The web
// newsreader has WebReader.
type WebApp uint8

const (
	WebAdmin WebApp = iota
	WebPeers
	webApps
)

// WebApps lists the apps in the order they are reported.
var WebApps = [webApps]WebApp{WebAdmin, WebPeers}

// String is the label of the app: admin or peers.
func (a WebApp) String() string { return [webApps]string{"admin", "peers"}[a] }

// WebAppCounts counts the requests of the apps since the start. The zero value is ready
// to use.
type WebAppCounts [webApps][webResults]atomic.Int64

// Record counts a request.
func (c *WebAppCounts) Record(app WebApp, result WebResult) { c[app][result].Add(1) }

// Snapshot reads the counters, indexed by WebApp and WebResult.
func (c *WebAppCounts) Snapshot() (counts [webApps][webResults]int64) {
	for app := range c {
		for result := range c[app] {
			counts[app][result] = c[app][result].Load()
		}
	}
	return counts
}
