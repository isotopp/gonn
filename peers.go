package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"gonn/internal/password"
	"gonn/internal/peers"
)

const peerIdentityFile = "identity.yaml"

func readPeerRegistry(root string) (peers.Registry, error) {
	return loadPeerRegistry(root, false)
}

func reloadPeerRegistry(root string) (peers.Registry, error) {
	registry, err := loadPeerRegistry(root, true)
	if err != nil {
		return peers.Registry{}, err
	}
	for _, peer := range registry.Entries() {
		dir := filepath.Join(root, peer.Name)
		if err := ensurePeerSubscriptionFiles(dir); err != nil {
			return peers.Registry{}, err
		}
		if err := writeEffectiveSubscription(dir, peer.Subscription.Effective); err != nil {
			return peers.Registry{}, err
		}
	}
	return registry, nil
}

func loadPeerRegistry(root string, recomputeSubscriptions bool) (peers.Registry, error) {
	dirs, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return peers.Registry{}, nil
	}
	if err != nil {
		return peers.Registry{}, err
	}
	var entries []peers.Peer
	for _, dir := range dirs {
		if !dir.IsDir() || !peers.ValidName(dir.Name()) {
			continue
		}
		peerDir := filepath.Join(root, dir.Name())
		peer, err := readPeer(filepath.Join(peerDir, peerIdentityFile))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return peers.Registry{}, err
		}
		peer.Name = dir.Name()
		peer.Subscription, err = readPeerSubscription(peerDir, recomputeSubscriptions)
		if err != nil {
			return peers.Registry{}, err
		}
		entries = append(entries, peer)
	}
	return peers.NewRegistry(entries)
}

func readPeer(path string) (peers.Peer, error) {
	var peer peers.Peer
	info, err := os.Lstat(path)
	if err != nil {
		return peer, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return peer, fmt.Errorf("%s must be a private regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return peer, err
	}
	defer f.Close()
	decoder := yaml.NewDecoder(f)
	decoder.KnownFields(true)
	if err := decoder.Decode(&peer); err != nil {
		// YAML errors may contain scalar contents, including passwords.
		return peer, fmt.Errorf("%s contains invalid peer identity YAML", path)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return peer, fmt.Errorf("%s must contain one peer identity document", path)
	}
	return peer, nil
}

func (s *controlServer) authenticateInbound(username, secret string) (peers.FeedIdentity, bool) {
	s.mu.Lock()
	active := s.peers
	s.mu.Unlock()
	return active.AuthenticateInbound(username, secret)
}

func (s *controlServer) listPeers() string {
	var output strings.Builder
	for _, peer := range s.peers.Entries() {
		directions := "inactive"
		switch {
		case peer.Inbound != nil && peer.Outbound != nil:
			directions = "inbound,outbound"
		case peer.Inbound != nil:
			directions = "inbound"
		case peer.Outbound != nil:
			directions = "outbound"
		}
		fmt.Fprintf(&output, "%s\t%s\n", peer.Name, directions)
	}
	return output.String()
}

func (s *controlServer) peerStatus(args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a peer name")
	}
	peer, found := s.peers.Lookup(args[0])
	if !found {
		return "", fmt.Errorf("unknown peer %q", args[0])
	}
	inbound, outbound := "disabled", "disabled"
	if peer.Inbound != nil {
		inbound = peer.Inbound.Username
	}
	if peer.Outbound != nil {
		outbound = peer.Outbound.Address + " (" + peer.Outbound.Username + ")"
	}
	return fmt.Sprintf("%s\ninbound: %s\noutbound: %s\n", peer.Name, inbound, outbound), nil
}

func (s *controlServer) setInboundPeer(args []string) (string, error) {
	if len(args) != 3 {
		return "", errors.New("expected a peer, username, and password")
	}
	peer, _ := s.peers.Lookup(args[0])
	peer.Name = args[0]
	verifier, err := password.Hash(args[2])
	if err != nil {
		return "", err
	}
	peer.Inbound = &peers.Inbound{Username: args[1], Verifier: verifier}
	return s.savePeer(peer)
}

func (s *controlServer) setOutboundPeer(args []string) (string, error) {
	if len(args) < 4 || (len(args)-4)%2 != 0 {
		return "", errors.New("expected a peer, address, username, password, and optional TLS settings")
	}
	peer, _ := s.peers.Lookup(args[0])
	peer.Name = args[0]
	if peer.Outbound == nil {
		peer.Outbound = &peers.Outbound{}
	}
	peer.Outbound.Address, peer.Outbound.Username, peer.Outbound.Password = args[1], args[2], args[3]
	for i := 4; i < len(args); i += 2 {
		switch args[i] {
		case "tls-mode":
			peer.Outbound.TLSMode = args[i+1]
		case "tls-ca":
			peer.Outbound.TLSCA = args[i+1]
		case "tls-name":
			peer.Outbound.TLSName = args[i+1]
		default:
			return "", errors.New("unknown outbound TLS setting")
		}
	}
	return s.savePeer(peer)
}

func (s *controlServer) removePeerDirection(args []string, inbound bool) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a peer name")
	}
	peer, found := s.peers.Lookup(args[0])
	if !found {
		return "", fmt.Errorf("unknown peer %q", args[0])
	}
	if inbound {
		peer.Inbound = nil
	} else {
		peer.Outbound = nil
	}
	return s.savePeer(peer)
}

func (s *controlServer) savePeer(peer peers.Peer) (string, error) {
	next, err := s.peers.WithPeer(peer)
	if err != nil {
		return "", err
	}
	root := sitePath(s.site, s.cfg.Paths.Peers)
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	dir := filepath.Join(root, peer.Name)
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", fmt.Errorf("peer directory %s must be private", dir)
	}
	if err := ensurePeerSubscriptionFiles(dir); err != nil {
		return "", err
	}
	if err := replaceYAML(filepath.Join(dir, peerIdentityFile), peer); err != nil {
		return "", err
	}
	s.peers = next
	return peer.Name + "\n", nil
}
