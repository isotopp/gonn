package admissionstate

import "strings"

// Store names identify the site's stores in the sync round, in the
// admission state, in the fault file of a gonnfaults build, and in the
// logs and metrics: "cycbuff:<name>", "metadata" and "queue:<peer>". The
// helpers below are the only place that builds and parses them.

// MetadataStore is the store name of the metadata database. Only its
// failure changes the state to Failed.
const MetadataStore = "metadata"

const (
	cycbuffPrefix = "cycbuff:"
	queuePrefix   = "queue:"
)

// StoreKind is the kind of store a store name names.
type StoreKind int

const (
	// StoreUnknown is a name that names no store.
	StoreUnknown StoreKind = iota
	// StoreCycbuff is a cycbuff, named by its buffer name.
	StoreCycbuff
	// StoreMetadata is the metadata database.
	StoreMetadata
	// StoreQueue is a peer's outbound queue, named by its peer.
	StoreQueue
)

func (k StoreKind) String() string {
	switch k {
	case StoreCycbuff:
		return "cycbuff"
	case StoreMetadata:
		return "metadata"
	case StoreQueue:
		return "queue"
	default:
		return "unknown"
	}
}

// CycbuffStore returns the store name of the named cycbuff.
func CycbuffStore(buffer string) string { return cycbuffPrefix + buffer }

// QueueStore returns the store name of the peer's outbound queue.
func QueueStore(peer string) string { return queuePrefix + peer }

// ParseStore returns the kind of store name names, and the cycbuff's or
// peer's name in it; that is empty for the metadata store. A name that
// names no store, also one with an empty cycbuff or peer name, is
// StoreUnknown.
func ParseStore(name string) (StoreKind, string) {
	if name == MetadataStore {
		return StoreMetadata, ""
	}
	if buffer, ok := strings.CutPrefix(name, cycbuffPrefix); ok && buffer != "" {
		return StoreCycbuff, buffer
	}
	if peer, ok := strings.CutPrefix(name, queuePrefix); ok && peer != "" {
		return StoreQueue, peer
	}
	return StoreUnknown, ""
}
