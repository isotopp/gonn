package management

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/peers"
)

// LegacyPeers lists the legacy peers of the registry with their addresses.
func LegacyPeers(registry peers.Registry) []counters.LegacyPeer {
	var legacy []counters.LegacyPeer
	for _, peer := range registry.Entries() {
		if peer.Legacy == nil {
			continue
		}
		directions := DirectionsOf(peer)
		entry := counters.LegacyPeer{Name: peer.Name}
		if directions.Inbound != nil {
			entry.From = directions.Inbound.From
		}
		if directions.Outbound != nil {
			entry.Outbound = directions.Outbound.Address
		}
		legacy = append(legacy, entry)
	}
	return legacy
}

// refuseLogin refuses an NNTP login for a legacy peer.
func refuseLogin(peer peers.Peer) error {
	if peer.Legacy == nil {
		return nil
	}
	return fmt.Errorf("peer %q is legacy and cannot have an NNTP login; first remove its legacy feeds: %s",
		peer.Name, removals(peer.Name, "legacy ", peer.HasInbound(), peer.HasOutbound()))
}

// refuseLegacy refuses a legacy feed for a peer with an NNTP login, so that
// no feed falls back from TLS and a login to an address.
func refuseLegacy(peer peers.Peer) error {
	if peer.Inbound == nil && peer.Outbound == nil {
		return nil
	}
	return fmt.Errorf("peer %q has an NNTP login and cannot be legacy; first remove its agreements: %s",
		peer.Name, removals(peer.Name, "", peer.Inbound != nil, peer.Outbound != nil))
}

func removals(name, kind string, inbound, outbound bool) string {
	var commands []string
	if inbound {
		commands = append(commands, fmt.Sprintf("gonn peer %sinbound remove %s", kind, name))
	}
	if outbound {
		commands = append(commands, fmt.Sprintf("gonn peer %soutbound remove %s", kind, name))
	}
	return strings.Join(commands, " and ")
}

// legacyPeer returns the peer that args name first, with a legacy agreement
// to change. The settings follow it in args as name and value pairs.
func legacyPeer(registry peers.Registry, args []string) (peers.Peer, error) {
	if len(args)%2 != 1 {
		return peers.Peer{}, errors.New("expected a peer and settings")
	}
	peer, _ := registry.Lookup(args[0])
	peer.Name = args[0]
	if err := refuseLegacy(peer); err != nil {
		return peers.Peer{}, err
	}
	if peer.Legacy == nil {
		peer.Legacy = &peers.Legacy{}
	}
	return peer, nil
}

// LegacyInboundPeer returns the peer args name as a legacy peer that feeds
// this site from the hosts, addresses and networks args give, in place of
// those it had. The settings are "from" and path-identity. What is left out stays
// as it is, but a new agreement needs "from". The caller saves it with SavePeer.
func LegacyInboundPeer(registry peers.Registry, args []string) (peers.Peer, error) {
	peer, err := legacyPeer(registry, args)
	if err != nil {
		return peers.Peer{}, err
	}
	var from []peers.LegacySource
	var identities []string
	for i := 1; i < len(args); i += 2 {
		switch args[i] {
		case "from":
			source, err := peers.ParseLegacySource(args[i+1])
			if err != nil {
				return peers.Peer{}, err
			}
			if !slices.Contains(from, source) {
				from = append(from, source)
			}
		case pathIdentitySetting:
			identities = append(identities, args[i+1])
		default:
			return peers.Peer{}, errors.New("unknown legacy inbound setting")
		}
	}
	if len(from) > 0 {
		peer.Legacy.From = from
	}
	if len(peer.Legacy.From) == 0 {
		return peers.Peer{}, errors.New("expected a host name, an address or a network that the peer connects from")
	}
	if err := setPathIdentities(&peer, identities); err != nil {
		return peers.Peer{}, err
	}
	return peer, nil
}

// LegacyOutboundPeer returns the peer args name as a legacy peer that this
// site feeds. The settings are address, a host with or without a port,
// connections, path-identity and paused. What is left out stays as it is, but a new
// agreement needs the address. The caller saves it with SavePeer.
func LegacyOutboundPeer(registry peers.Registry, args []string) (peers.Peer, error) {
	peer, err := legacyPeer(registry, args)
	if err != nil {
		return peers.Peer{}, err
	}
	var outbound peers.LegacyOutbound
	if peer.Legacy.Outbound != nil {
		outbound = *peer.Legacy.Outbound
	}
	var identities []string
	for i := 1; i < len(args); i += 2 {
		value := args[i+1]
		switch args[i] {
		case "address":
			if outbound.Host, outbound.Port, err = peers.ParseLegacyAddress(value); err != nil {
				return peers.Peer{}, err
			}
		case "connections":
			if err := outbound.Connections.UnmarshalText([]byte(value)); err != nil {
				return peers.Peer{}, err
			}
		case pathIdentitySetting:
			identities = append(identities, value)
		case pausedSetting:
			if err := beginPaused(&peer, value); err != nil {
				return peers.Peer{}, err
			}
		default:
			return peers.Peer{}, errors.New("unknown legacy outbound setting")
		}
	}
	if outbound.Host == "" {
		return peers.Peer{}, fmt.Errorf("peer %q has no legacy outbound feed; give the host", peer.Name)
	}
	peer.Legacy.Outbound = &outbound
	if err := setPathIdentities(&peer, identities); err != nil {
		return peers.Peer{}, err
	}
	return peer, nil
}

// PeerWithoutLegacyDirection returns the peer args name without its inbound
// or outbound legacy feed. Without either, the peer is no longer legacy. The
// caller saves it with SavePeer.
func PeerWithoutLegacyDirection(registry peers.Registry, args []string, inbound bool) (peers.Peer, error) {
	if len(args) != 1 {
		return peers.Peer{}, errors.New("expected a peer name")
	}
	peer, found := registry.Lookup(args[0])
	if !found {
		return peers.Peer{}, fmt.Errorf("unknown peer %q", args[0])
	}
	if inbound && peer.Inbound != nil || !inbound && peer.Outbound != nil {
		return peers.Peer{}, fmt.Errorf("this feed of peer %q has a login; remove it with %s", peer.Name, removals(peer.Name, "", inbound, !inbound))
	}
	if peer.Legacy == nil {
		return peer, nil
	}
	if inbound {
		peer.Legacy.From = nil
	} else {
		peer.Legacy.Outbound = nil
	}
	if !peer.HasInbound() && !peer.HasOutbound() {
		peer.Legacy = nil
	}
	return peer, nil
}
