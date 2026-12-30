package counters

import "sync/atomic"

// SessionState is what an NNTP session is for.
type SessionState uint8

const (
	// SessionLogin has not logged in.
	SessionLogin SessionState = iota
	// SessionReader is one of a reader, and SessionPeer of a peer.
	SessionReader
	SessionPeer
	sessionStates
)

// SessionStates lists the states in the order they are reported.
var SessionStates = [sessionStates]SessionState{SessionLogin, SessionReader, SessionPeer}

// String is the state's label: login, reader or peer.
func (s SessionState) String() string {
	return [sessionStates]string{"login", "reader", "peer"}[s]
}

// Refusal is why an NNTP connection was turned away.
type Refusal uint8

const (
	// RefusedFull is one more than the site takes in all, and RefusedLoginFull than may
	// wait for a login.
	RefusedFull Refusal = iota
	RefusedLoginFull
	// RefusedAddress is one more than may wait for a login from one address.
	RefusedAddress
	// RefusedPeer, RefusedAccount and RefusedReaders are over the share of a peer, of a
	// reader's account, and of all readers.
	RefusedPeer
	RefusedAccount
	RefusedReaders
	// RefusedDisplaced had a place, and lost it before its login to another network.
	RefusedDisplaced
	refusals
)

// Refusals lists the reasons in the order they are reported.
var Refusals = [refusals]Refusal{RefusedFull, RefusedLoginFull, RefusedAddress, RefusedPeer, RefusedAccount, RefusedReaders, RefusedDisplaced}

// String is the label of the reason.
func (r Refusal) String() string {
	return [refusals]string{"full", "login_full", "address", "peer", "account", "readers", "displaced"}[r]
}

// AcceptFailed is the label for connections that the system did not hand over. It is no
// Refusal, since gonn knows nothing of them.
const AcceptFailed = "accept_failed"

// Refused counts NNTP connections that were turned away. The zero value is ready to use.
type Refused [refusals]atomic.Int64

// Add counts one.
func (r *Refused) Add(reason Refusal) { r[reason].Add(1) }

// Snapshot reads the counters, indexed by Refusal.
func (r *Refused) Snapshot() (counts [refusals]int64) {
	for i := range r {
		counts[i] = r[i].Load()
	}
	return counts
}

// NNTPConnections are the NNTP sessions that are open, indexed by SessionState, and the
// connections that were turned away since the start, by Refusal.
type NNTPConnections struct {
	Sessions [sessionStates]int
	// Limit is how many sessions there may be in all.
	Limit        int
	Refused      [refusals]int64
	AcceptFailed int64
	// Commands are those of newsreaders since the start, by ReaderCommand.
	Commands [readerCommands]ReaderCommandSnapshot
}

// WebConnections are the open connections of a web listener, and those that it closed
// at once since the start.
type WebConnections struct {
	Service string
	Open    int
	// Limit is how many there may be in all, and 0 without a limit.
	Limit int
	// OverTotal and OverAddress were over the limit in all and for one address.
	OverTotal, OverAddress, AcceptFailed int64
}
