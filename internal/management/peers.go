package management

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/disksync"
	"github.com/isotopp/gonn/internal/password"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/sitefile"
)

// peerIdentityFile holds a peer's agreements and logins, in its peer
// directory.
const peerIdentityFile = "identity.yaml"

// LoadPeerRegistry reads the peer directories under root: each peer's
// identity file and subscription files. With recomputeSubscriptions, the
// effective subscriptions are computed again from the allowed and
// requested patterns, as a reload does.
func LoadPeerRegistry(root string, recomputeSubscriptions bool) (peers.Registry, error) {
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
		peer, err := ReadPeer(filepath.Join(peerDir, peerIdentityFile))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return peers.Registry{}, err
		}
		peer.Name = dir.Name()
		peer.Subscription, err = readSubscription(peerDir, recomputeSubscriptions)
		if err != nil {
			return peers.Registry{}, err
		}
		entries = append(entries, peer)
	}
	return peers.NewRegistry(entries)
}

// ReadPeer reads a peer identity file, which must be private.
func ReadPeer(path string) (peers.Peer, error) {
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
	err = decoder.Decode(&peer)
	if errors.Is(err, peers.ErrConnections) {
		return peer, fmt.Errorf("%s: %w", path, peers.ErrConnections)
	}
	if source, ok := errors.AsType[*peers.LegacySourceError](err); ok {
		return peer, fmt.Errorf("%s: %w", path, source)
	}
	if err != nil {
		// YAML errors may contain scalar contents, including passwords.
		return peer, fmt.Errorf("%s contains invalid peer identity YAML", path)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return peer, fmt.Errorf("%s must contain one peer identity document", path)
	}
	return peer, nil
}

// PeerList is the reply of gonn peer list: the peers by name. Like the
// other structured replies, the daemon sends it as JSON and the client
// prints it as JSON or as Text.
type PeerList struct {
	Peers []PeerDirections `json:"peers"`
}

// PeerDirections is a peer's configured feed directions, with its other
// settings; a direction without an agreement is null. It holds no password or
// verifier.
type PeerDirections struct {
	Name string `json:"name"`
	// Legacy says that the feeds run without TLS and a login, and that the
	// peer is known by its address.
	Legacy   bool               `json:"legacy"`
	Inbound  *InboundDirection  `json:"inbound"`
	Outbound *OutboundDirection `json:"outbound"`
	// PathIdentities are the identities the loop check looks for in Path:
	// the configured list, or else the peer's name.
	PathIdentities []string `json:"path_identities"`
	// SpamReportOnly says that the spam filter drops no article of the peer.
	SpamReportOnly bool `json:"spam_report_only"`
	// Subscription is what the operator allows and the peer requests.
	Subscription SubscriptionView `json:"subscription"`
	// ManagementUsers are the names of the dedicated subscription logins, sorted.
	ManagementUsers []string `json:"management_users"`
}

// InboundDirection is the agreement under which the peer feeds this site.
type InboundDirection struct {
	// Username is left out for a legacy peer, and From for any other.
	Username string `json:"username,omitempty"`
	// From is where a legacy peer connects from: host names, addresses and
	// networks.
	From   []string `json:"from,omitempty"`
	Paused bool     `json:"paused"`
	// HasPassword says that a password is set. None is ever shown.
	HasPassword bool `json:"has_password"`
}

// OutboundDirection is the agreement under which this site feeds the peer.
type OutboundDirection struct {
	Address string `json:"address"`
	// Username is left out for a legacy peer.
	Username string `json:"username,omitempty"`
	Paused   bool   `json:"paused"`
	// Connections is the largest number of connections to open.
	Connections int `json:"connections"`
	// HasPassword says that a password is set. None is ever shown.
	HasPassword bool `json:"has_password"`
	// TLSMode is implicit or starttls. It and the two below are left out for a
	// legacy peer, and those two also if they are not set.
	TLSMode string `json:"tls_mode,omitempty"`
	TLSName string `json:"tls_name,omitempty"`
	TLSCA   string `json:"tls_ca,omitempty"`
	// QueueWindowSeconds is how long an article waits for the peer at most.
	QueueWindowSeconds int64 `json:"queue_window_seconds"`
}

// ListPeers lists the peers and their configured feed directions.
func ListPeers(registry peers.Registry) PeerList {
	list := PeerList{Peers: []PeerDirections{}}
	for _, peer := range registry.Entries() {
		list.Peers = append(list.Peers, DirectionsOf(peer))
	}
	return list
}

// DirectionsOf is the peer's feed directions.
func DirectionsOf(peer peers.Peer) PeerDirections {
	directions := PeerDirections{Name: peer.Name, Legacy: peer.Legacy != nil, PathIdentities: peer.Identities(), SpamReportOnly: peer.SpamReportOnly,
		Subscription: viewOfSubscription(peer.Subscription), ManagementUsers: managementUsernames(peer)}
	window := int64(peer.QueueRetention() / time.Second)
	if peer.Inbound != nil {
		directions.Inbound = &InboundDirection{Username: peer.Inbound.Username, Paused: peer.InboundPaused, HasPassword: peer.Inbound.Verifier != ""}
	}
	if out := peer.Outbound; out != nil {
		directions.Outbound = &OutboundDirection{Address: out.Address, Username: out.Username, Paused: peer.OutboundPaused,
			Connections: out.ConnectionLimit(), HasPassword: out.Password != "", TLSMode: cmp.Or(out.TLSMode, peers.OutboundImplicit),
			TLSName: out.TLSName, TLSCA: out.TLSCA, QueueWindowSeconds: window}
	}
	if peer.HasLegacyInbound() {
		directions.Inbound = &InboundDirection{Paused: peer.InboundPaused}
		for _, source := range peer.Legacy.From {
			directions.Inbound.From = append(directions.Inbound.From, source.String())
		}
	}
	if peer.HasLegacyOutbound() {
		directions.Outbound = &OutboundDirection{Address: peer.Legacy.Outbound.Address(),
			Paused: peer.OutboundPaused, Connections: peer.Legacy.Outbound.ConnectionLimit(), QueueWindowSeconds: window}
	}
	return directions
}

func managementUsernames(peer peers.Peer) []string {
	names := []string{}
	for _, user := range peer.ManagementUsers {
		names = append(names, user.Username)
	}
	slices.Sort(names)
	return names
}

// Text lists the peers and their directions, one per line. A legacy peer has
// a mark before the directions, and where it connects from after them.
func (l PeerList) Text() string {
	var output strings.Builder
	for _, peer := range l.Peers {
		directions := "inactive"
		switch {
		case peer.Inbound != nil && peer.Outbound != nil:
			directions = "inbound,outbound"
		case peer.Inbound != nil:
			directions = "inbound"
		case peer.Outbound != nil:
			directions = "outbound"
		}
		if peer.Legacy {
			directions = "legacy," + directions
			if peer.Inbound != nil {
				directions += "\t" + strings.Join(peer.Inbound.From, ",")
			}
		}
		fmt.Fprintf(&output, "%s\t%s\n", peer.Name, directions)
	}
	return output.String()
}

// PeerStatus is the reply of gonn peer status: the peer's directions and
// its outbound work.
type PeerStatus struct {
	PeerDirections
	OutboundQueueWaiting int64 `json:"outbound_queue_waiting"`
	OutboundInFlight     int64 `json:"outbound_in_flight"`
	// OutboundOpenConnections is the number of connections open now;
	// Outbound.Connections is the most there may be.
	OutboundOpenConnections int `json:"outbound_open_connections"`
	// OutboundLastFailure is why the latest connection to the peer failed. It is missing if
	// none has since gonn started.
	OutboundLastFailure *DeliveryFailure `json:"outbound_last_failure,omitempty"`
}

// DeliveryFailure is a connection to a peer that failed. Step is a label of
// counters.DeliverySteps, and Over is whether the peer has answered offers since.
type DeliveryFailure struct {
	At    time.Time `json:"at"`
	Step  string    `json:"step"`
	Error string    `json:"error"`
	Over  bool      `json:"over"`
}

// DeliveryFailureOf returns the failure as gonn peer status has it, or nil for nil.
func DeliveryFailureOf(failure *counters.DeliveryFailure) *DeliveryFailure {
	if failure == nil {
		return nil
	}
	return &DeliveryFailure{At: failure.At.UTC().Truncate(time.Second), Step: failure.Step.String(), Error: failure.Text, Over: failure.Over}
}

// Text describes the peer on seven lines, and on one more the connections
// of its outbound agreement when it has one. The latest failure comes last, if there is
// one.
func (s PeerStatus) Text() string {
	inbound, outbound, connections := "disabled", "disabled", ""
	if s.Inbound != nil {
		who := s.Inbound.Username
		if s.Legacy {
			who = "legacy, from " + strings.Join(s.Inbound.From, ", ")
		}
		inbound = fmt.Sprintf("%s (%s)", directionState(s.Inbound.Paused), who)
	}
	if s.Outbound != nil {
		how := "as " + s.Outbound.Username
		if s.Legacy {
			how = "legacy"
		}
		outbound = fmt.Sprintf("%s (%s %s)", directionState(s.Outbound.Paused), s.Outbound.Address, how)
		connections = fmt.Sprintf("outbound connections: %d open, at most %d\n", s.OutboundOpenConnections, s.Outbound.Connections)
	}
	spam := "check"
	if s.SpamReportOnly {
		spam = "report"
	}
	failure := ""
	if last := s.OutboundLastFailure; last != nil {
		state := "the peer has answered no offer since"
		if last.Over {
			state = "over, the peer has answered offers since"
		}
		failure = fmt.Sprintf("outbound last failure: %s, %s: %s\noutbound last failure state: %s\n", last.At.Format(time.RFC3339), last.Step, oneLine(last.Error), state)
	}
	return fmt.Sprintf("%s\npath identities: %s\nspam filter: %s\ninbound: %s\noutbound: %s\n%soutbound queue: %d waiting\noutbound in flight: %d\n%s",
		s.Name, strings.Join(s.PathIdentities, ", "), spam, inbound, outbound, connections, s.OutboundQueueWaiting, s.OutboundInFlight, failure)
}

func directionState(paused bool) string {
	if paused {
		return "paused"
	}
	return "active"
}

// pathIdentitySetting is the name of the setting, in the args of the
// inbound, outbound and legacy set actions, that gives one Path identity.
const pathIdentitySetting = "path-identity"

// InboundPeer returns the peer args name with the inbound agreement args
// give: a username, a password, which is stored as a verifier, and
// optional path-identity settings as name and value pairs. When username and
// password are both empty, the peer keeps those it has. The caller saves it
// with SavePeer.
func InboundPeer(registry peers.Registry, args []string) (peers.Peer, error) {
	if len(args) < 3 || (len(args)-3)%2 != 0 {
		return peers.Peer{}, errors.New("expected a peer, username, password, and optional path identities")
	}
	peer, _ := registry.Lookup(args[0])
	peer.Name = args[0]
	if err := refuseLogin(peer); err != nil {
		return peers.Peer{}, err
	}
	var identities []string
	for i := 3; i < len(args); i += 2 {
		if args[i] != pathIdentitySetting {
			return peers.Peer{}, errors.New("unknown inbound setting")
		}
		identities = append(identities, args[i+1])
	}
	if err := setPathIdentities(&peer, identities); err != nil {
		return peers.Peer{}, err
	}
	if args[1] == "" && args[2] == "" {
		if peer.Inbound == nil {
			return peers.Peer{}, fmt.Errorf("peer %q has no inbound agreement; give the username", args[0])
		}
		return peer, nil
	}
	verifier, err := password.Hash(args[2])
	if err != nil {
		return peers.Peer{}, err
	}
	peer.Inbound = &peers.Inbound{Username: args[1], Verifier: verifier}
	return peer, nil
}

// setPathIdentities replaces the peer's Path identities with the values
// given, lowercased and without repeats; an empty value adds none, so a
// single one clears the list. Without values the list is kept.
func setPathIdentities(peer *peers.Peer, values []string) error {
	if values == nil {
		return nil
	}
	var identities []string
	for _, value := range values {
		if value == "" {
			continue
		}
		identity := strings.ToLower(value)
		if !article.ValidPathIdentity(identity) {
			return fmt.Errorf("invalid path identity %q", value)
		}
		if !slices.Contains(identities, identity) {
			identities = append(identities, identity)
		}
	}
	peer.PathIdentities = identities
	return nil
}

// OutboundPeer returns the peer args name with the outbound agreement args
// give: an address, a username, a password, and optional TLS, connections,
// path-identity and paused settings as name and value pairs. Without a
// password, the peer keeps the one it has, and then the address and the
// username must be empty or those it has. The caller saves it with SavePeer.
func OutboundPeer(registry peers.Registry, args []string) (peers.Peer, error) {
	if len(args) < 4 || (len(args)-4)%2 != 0 {
		return peers.Peer{}, errors.New("expected a peer, address, username, password, and optional settings")
	}
	peer, _ := registry.Lookup(args[0])
	peer.Name = args[0]
	if err := refuseLogin(peer); err != nil {
		return peers.Peer{}, err
	}
	keep := args[1] == "" && args[2] == "" && args[3] == ""
	if out := peer.Outbound; out != nil && args[3] == "" {
		if args[1] != "" && args[1] != out.Address || args[2] != "" && args[2] != out.Username {
			return peers.Peer{}, errors.New("another address or username needs the password too")
		}
		keep = true
	}
	if peer.Outbound == nil {
		if keep {
			return peers.Peer{}, fmt.Errorf("peer %q has no outbound agreement; give the address and the username", args[0])
		}
		peer.Outbound = &peers.Outbound{}
	}
	if !keep {
		peer.Outbound.Address, peer.Outbound.Username, peer.Outbound.Password = args[1], args[2], args[3]
	}
	var identities []string
	for i := 4; i < len(args); i += 2 {
		switch args[i] {
		case pathIdentitySetting:
			identities = append(identities, args[i+1])
		case pausedSetting:
			if err := beginPaused(&peer, args[i+1]); err != nil {
				return peers.Peer{}, err
			}
		case "tls-mode":
			peer.Outbound.TLSMode = args[i+1]
		case "tls-ca":
			peer.Outbound.TLSCA = args[i+1]
		case "tls-name":
			peer.Outbound.TLSName = args[i+1]
		case "connections":
			if err := peer.Outbound.Connections.UnmarshalText([]byte(args[i+1])); err != nil {
				return peers.Peer{}, err
			}
		default:
			return peers.Peer{}, errors.New("unknown outbound setting")
		}
	}
	if err := setPathIdentities(&peer, identities); err != nil {
		return peers.Peer{}, err
	}
	return peer, nil
}

// pausedSetting is the name of the setting, in the args of the outbound and
// legacy outbound set actions, that pauses the feed with the same change. So a
// new one sends nothing before it is resumed.
const pausedSetting = "paused"

func beginPaused(peer *peers.Peer, value string) error {
	if value != "true" {
		return errors.New("paused can only be true; gonn peer resume ends a pause")
	}
	peer.OutboundPaused = true
	return nil
}

// CheckOutboundFromWeb refuses what the web may not do with an outbound
// agreement (ADR 0003 of the web admin interface). args are those from which
// OutboundPeer made peer. gonn sends the stored password to whoever answers at
// the address and has a certificate for the name, so without the password in
// args, all that decides on that stays as it is. Texts are compared as they are:
// a name in other letters is another one, which costs an honest user only the
// password. Nobody in the browser says which file the daemon reads.
func CheckOutboundFromWeb(registry peers.Registry, peer peers.Peer, args []string) error {
	var before peers.Outbound
	if known, _ := registry.Lookup(peer.Name); known.Outbound != nil {
		before = *known.Outbound
	}
	after := *peer.Outbound
	if after.TLSCA != before.TLSCA {
		return fmt.Errorf("the CA file can only be set on the server, with gonn peer outbound set %s --tls-ca <file>", peer.Name)
	}
	mode := func(out peers.Outbound) string { return cmp.Or(out.TLSMode, peers.OutboundImplicit) }
	if args[3] == "" && (after.Address != before.Address || mode(after) != mode(before) || after.TLSName != before.TLSName) {
		return errors.New("another address, TLS mode or TLS name needs the password too, since gonn would send the stored one there")
	}
	return nil
}

// PeerWithoutDirection returns the peer args name without its inbound or
// outbound agreement. The caller saves it with SavePeer.
func PeerWithoutDirection(registry peers.Registry, args []string, inbound bool) (peers.Peer, error) {
	if len(args) != 1 {
		return peers.Peer{}, errors.New("expected a peer name")
	}
	peer, found := registry.Lookup(args[0])
	if !found {
		return peers.Peer{}, fmt.Errorf("unknown peer %q", args[0])
	}
	if inbound {
		if peer.HasLegacyInbound() {
			return peers.Peer{}, fmt.Errorf("the inbound feed of peer %q is legacy; remove it with %s", peer.Name, removals(peer.Name, "legacy ", true, false))
		}
		peer.Inbound = nil
	} else {
		if peer.HasLegacyOutbound() {
			return peers.Peer{}, fmt.Errorf("the outbound feed of peer %q is legacy; remove it with %s", peer.Name, removals(peer.Name, "legacy ", false, true))
		}
		peer.Outbound = nil
	}
	return peer, nil
}

// PeerWithSpam returns the peer args name with what the spam filter does with
// its articles: report them only, or check them as the site's settings say. The
// caller saves it with SavePeer.
func PeerWithSpam(registry peers.Registry, args []string) (peers.Peer, error) {
	if len(args) != 2 || args[1] != "report" && args[1] != "check" {
		return peers.Peer{}, errors.New("expected a peer name, and report or check")
	}
	peer, found := registry.Lookup(args[0])
	if !found {
		return peers.Peer{}, fmt.Errorf("unknown peer %q", args[0])
	}
	peer.SpamReportOnly = args[1] == "report"
	return peer, nil
}

// SavePeer writes peer's identity file, creating its private peer
// directory and subscription files when they are missing, and returns the
// registry with peer in it. The file gets the peer as the registry has it,
// without a pause that lost its agreement. If it has changes that are not
// loaded, SavePeer writes nothing. The caller publishes the registry.
func SavePeer(root string, registry peers.Registry, peer peers.Peer) (peers.Registry, error) {
	next, err := registry.WithPeer(peer)
	if err != nil {
		return peers.Registry{}, err
	}
	if err := CheckPeerLoaded(root, registry, peer.Name); err != nil {
		return peers.Registry{}, err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return peers.Registry{}, err
	}
	dir := filepath.Join(root, peer.Name)
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return peers.Registry{}, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return peers.Registry{}, err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return peers.Registry{}, fmt.Errorf("peer directory %s must be private", dir)
	}
	if err := ensureSubscriptionFiles(dir); err != nil {
		return peers.Registry{}, err
	}
	saved, _ := next.Lookup(peer.Name)
	if err := sitefile.UpdateYAML(filepath.Join(dir, peerIdentityFile), saved); err != nil {
		return peers.Registry{}, err
	}
	return next, nil
}

// CheckPeerLoaded refuses to save over changes to the named peer's identity file
// that are not loaded, also if the registry does not have the peer yet.
func CheckPeerLoaded(root string, registry peers.Registry, name string) error {
	path := filepath.Join(root, name, peerIdentityFile)
	return sitefile.CheckLoaded(path, func() (bool, error) {
		loaded, found := registry.Lookup(name)
		if !found {
			return false, nil
		}
		peer, err := ReadPeer(path)
		if err != nil {
			return false, err
		}
		peer.Name = name
		// A registry can change what the file says, so it goes through one too.
		alone, err := peers.NewRegistry([]peers.Peer{peer})
		if err != nil {
			return false, err
		}
		peer, _ = alone.Lookup(name)
		return sitefile.SameYAML(peer, loaded)
	})
}

// RemovedPeersDir is the directory, under the peer root, that removed
// peers' directories move to. Its name is not a valid peer name, so the
// registry never loads it.
const RemovedPeersDir = ".removed"

// MovePeerAside moves the named peer's directory to
// .removed/<name>-<UTC time>/ under root and returns the new path. The
// directory is kept, not deleted, so a removal can be undone by moving it
// back and reloading.
func MovePeerAside(root, name string, now time.Time) (string, error) {
	if !peers.ValidName(name) {
		return "", fmt.Errorf("invalid peer name %q", name)
	}
	removed := filepath.Join(root, RemovedPeersDir)
	if err := os.MkdirAll(removed, 0700); err != nil {
		return "", err
	}
	target := filepath.Join(removed, name+"-"+now.UTC().Format("20060102T150405Z"))
	if _, err := os.Lstat(target); err == nil {
		return "", fmt.Errorf("%s already exists; try again in a second", target)
	}
	if err := os.Rename(filepath.Join(root, name), target); err != nil {
		return "", err
	}
	for _, dir := range []string{removed, root} {
		if err := syncDir(dir); err != nil {
			return target, fmt.Errorf("sync directory %s: %w", dir, err)
		}
	}
	return target, nil
}

func syncDir(dir string) error {
	file, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(disksync.File(file), file.Close())
}

// PeerWithUser returns the peer args name with a dedicated subscription
// login: added (create), or with its password replaced. The caller saves
// it with SavePeer.
func PeerWithUser(registry peers.Registry, args []string, create bool) (peers.Peer, error) {
	if len(args) != 3 {
		return peers.Peer{}, errors.New("expected a peer, username, and password")
	}
	peer, exists := registry.Lookup(args[0])
	if !exists {
		return peers.Peer{}, fmt.Errorf("unknown peer %q", args[0])
	}
	username := args[1]
	index := peerUserIndex(peer, username)
	if create && index >= 0 {
		return peers.Peer{}, fmt.Errorf("peer user %q already exists", username)
	}
	if !create && index < 0 {
		return peers.Peer{}, fmt.Errorf("unknown peer user %q", username)
	}
	verifier, err := password.Hash(args[2])
	if err != nil {
		return peers.Peer{}, err
	}
	user := peers.ManagementUser{Username: username, Verifier: verifier}
	if create {
		peer.ManagementUsers = append(peer.ManagementUsers, user)
	} else {
		peer.ManagementUsers[index] = user
	}
	return peer, nil
}

// PeerWithoutUser returns the peer args name without the subscription
// login args name. The caller saves it with SavePeer.
func PeerWithoutUser(registry peers.Registry, args []string) (peers.Peer, error) {
	if len(args) != 2 {
		return peers.Peer{}, errors.New("expected a peer and username")
	}
	peer, exists := registry.Lookup(args[0])
	if !exists {
		return peers.Peer{}, fmt.Errorf("unknown peer %q", args[0])
	}
	index := peerUserIndex(peer, args[1])
	if index < 0 {
		return peers.Peer{}, fmt.Errorf("unknown peer user %q", args[1])
	}
	peer.ManagementUsers = slices.Delete(peer.ManagementUsers, index, index+1)
	return peer, nil
}

// ListPeerUsers lists the subscription logins of the peer args name, one
// per line, sorted.
func ListPeerUsers(registry peers.Registry, args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a peer name")
	}
	peer, exists := registry.Lookup(args[0])
	if !exists {
		return "", fmt.Errorf("unknown peer %q", args[0])
	}
	var out strings.Builder
	for _, name := range managementUsernames(peer) {
		out.WriteString(name + "\n")
	}
	return out.String(), nil
}

func peerUserIndex(peer peers.Peer, username string) int {
	return slices.IndexFunc(peer.ManagementUsers, func(user peers.ManagementUser) bool {
		return user.Username == username
	})
}
