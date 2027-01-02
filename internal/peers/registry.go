package peers

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/password"
)

type Peer struct {
	Name     string    `yaml:"-"`
	Inbound  *Inbound  `yaml:"inbound,omitempty"`
	Outbound *Outbound `yaml:"outbound,omitempty"`
	// Legacy is set for a peer that is known by its address. It then has
	// neither of the two above; see HasInbound and HasOutbound.
	Legacy *Legacy `yaml:"legacy,omitempty"`
	// InboundPaused and OutboundPaused belong to the agreements above. A
	// Registry clears the pause of a direction that has no agreement.
	InboundPaused   bool             `yaml:"inbound-paused,omitempty"`
	OutboundPaused  bool             `yaml:"outbound-paused,omitempty"`
	ManagementUsers []ManagementUser `yaml:"management-users,omitempty"`
	// PathIdentities are the names the peer puts in Path, lowercase.
	// Without them, the peer's name is its only identity; see Identities.
	PathIdentities []string `yaml:"path-identities,omitempty"`
	// SpamReportOnly has the spam filter only report the peer's articles,
	// whatever its checks say.
	SpamReportOnly bool         `yaml:"spam-report-only,omitempty"`
	Subscription   Subscription `yaml:"-"`
}

// Identities returns the Path identities by which the loop check knows
// the peer: its configured list, or else its name (RFC 5537 section 3.6).
func (p Peer) Identities() []string {
	if len(p.PathIdentities) == 0 {
		return []string{p.Name}
	}
	return slices.Clone(p.PathIdentities)
}

// HasInbound reports whether the peer has an agreement to feed this site,
// with a login or as a legacy peer.
func (p Peer) HasInbound() bool {
	return p.Inbound != nil || p.HasLegacyInbound()
}

// HasLegacyInbound reports whether the peer may feed this site from its
// addresses, without TLS and a login.
func (p Peer) HasLegacyInbound() bool {
	return p.Legacy != nil && len(p.Legacy.From) > 0
}

// HasOutbound reports whether this site has an agreement to feed the peer,
// with a login or as a legacy peer.
func (p Peer) HasOutbound() bool {
	return p.Outbound != nil || p.HasLegacyOutbound()
}

// HasLegacyOutbound reports whether this site feeds the peer without TLS and a
// login.
func (p Peer) HasLegacyOutbound() bool {
	return p.Legacy != nil && p.Legacy.Outbound != nil
}

// QueueRetention returns how long articles wait for the peer. Without an
// outbound agreement, the default window holds.
func (p Peer) QueueRetention() time.Duration {
	switch {
	case p.Outbound != nil:
		return p.Outbound.QueueRetention()
	case p.HasLegacyOutbound():
		return p.Legacy.Outbound.QueueRetention()
	}
	return DefaultQueueWindow
}

type Inbound struct {
	Username string `yaml:"username"`
	Verifier string `yaml:"verifier"`
}

// ManagementUser is a dedicated subscription login stored with one peer.
type ManagementUser struct {
	Username string `yaml:"username"`
	Verifier string `yaml:"verifier"`
}

// ManagementCredential identifies an exact active credential and its scope.
// It is comparable so a caller can check that authentication still applies
// when authorizing a subsequent operation.
type ManagementCredential struct {
	Peer, Username string
	verifier       string
}

// Verify checks a management login's secret against the credential. The
// zero credential, which ManagementCredential returns for an unknown name,
// is checked against password.CheckLogin's dummy verifier and never
// verifies, so an unknown name costs a hash too.
func (c ManagementCredential) Verify(secret string) bool {
	return password.CheckLogin(c.verifier, c.Username != "", secret)
}

type Outbound struct {
	Address     string        `yaml:"address"`
	Username    string        `yaml:"username"`
	Password    string        `yaml:"password"`
	QueueWindow time.Duration `yaml:"queue-window,omitempty"`
	TLSMode     string        `yaml:"tls-mode,omitempty"`
	TLSCA       string        `yaml:"tls-ca,omitempty"`
	TLSName     string        `yaml:"tls-name,omitempty"`
	// Connections is the agreed number; see ConnectionLimit.
	Connections Connections `yaml:"connections,omitempty"`
}

const (
	DefaultQueueWindow = 7 * 24 * time.Hour
	// DefaultConnections is the connection limit of an agreement that
	// names none, and MaxConnections the largest it may name.
	DefaultConnections = 4
	MaxConnections     = 16
	OutboundImplicit   = "implicit"
	OutboundStartTLS   = "starttls"
)

func (o Outbound) QueueRetention() time.Duration { return queueRetention(o.QueueWindow) }

func queueRetention(window time.Duration) time.Duration {
	if window == 0 {
		return DefaultQueueWindow
	}
	return window
}

// ConnectionLimit returns the largest number of connections to open to the
// peer at a time.
func (o Outbound) ConnectionLimit() int { return connectionLimit(o.Connections) }

func connectionLimit(connections Connections) int {
	if connections == 0 {
		return DefaultConnections
	}
	return int(connections)
}

// Connections is the number of connections an outbound agreement names, 1
// to MaxConnections, or 0 when it names none.
type Connections int

// ErrConnections reports a number of connections out of range.
var ErrConnections = fmt.Errorf("outbound connections must be in the range 1–%d", MaxConnections)

// UnmarshalText reads the number from a command or a peer file. It refuses
// a 0, which would otherwise pass for no number.
func (c *Connections) UnmarshalText(text []byte) error {
	value, err := strconv.Atoi(string(text))
	if err != nil || value < 1 || value > MaxConnections {
		return ErrConnections
	}
	*c = Connections(value)
	return nil
}

// FeedIdentity grants rights for one configured peer after inbound
// authentication. It is comparable, so a caller can check that the login it
// came from is still the peer's one.
type FeedIdentity struct {
	Peer, Username string
	verifier       string
}

// FeedIdentity returns what a login of the peer gives now, or the zero
// identity if the peer has no login for an inbound feed.
func (p Peer) FeedIdentity() FeedIdentity {
	if p.Inbound == nil {
		return FeedIdentity{}
	}
	return FeedIdentity{Peer: p.Name, Username: p.Inbound.Username, verifier: p.Inbound.Verifier}
}

// Registry is an immutable snapshot of the site's active peer configuration.
type Registry struct {
	peers      map[string]Peer
	inbound    map[string]string
	management map[string]ManagementCredential
}

// NewRegistry returns a registry of the entries, or an error when one is
// invalid, a name is used twice, or two legacy peers have an address in
// common. Every registry is made here, so this is where a pause ends with its
// agreement: a direction without one is not paused in the registry, whatever
// its entry says, and starts unpaused when it is set up again.
func NewRegistry(entries []Peer) (Registry, error) {
	registry := Registry{
		peers:      make(map[string]Peer, len(entries)),
		inbound:    make(map[string]string),
		management: make(map[string]ManagementCredential),
	}
	for _, peer := range entries {
		if err := validate(peer); err != nil {
			return Registry{}, fmt.Errorf("peer %q: %w", peer.Name, err)
		}
		if _, exists := registry.peers[peer.Name]; exists {
			return Registry{}, fmt.Errorf("peer %q is configured more than once", peer.Name)
		}
		if peer.Inbound != nil {
			name := peer.Inbound.Username
			if other, exists := registry.inbound[name]; exists {
				return Registry{}, fmt.Errorf("inbound username %q is already used by peer %q", name, other)
			}
			registry.inbound[name] = peer.Name
			if err := registry.addManagementCredential(peer.Name, name, peer.Inbound.Verifier); err != nil {
				return Registry{}, err
			}
		}
		for _, user := range peer.ManagementUsers {
			if err := registry.addManagementCredential(peer.Name, user.Username, user.Verifier); err != nil {
				return Registry{}, err
			}
		}
		if err := registry.checkLegacySources(peer); err != nil {
			return Registry{}, err
		}
		peer.InboundPaused = peer.InboundPaused && peer.HasInbound()
		peer.OutboundPaused = peer.OutboundPaused && peer.HasOutbound()
		registry.peers[peer.Name] = peer.clone()
	}
	return registry, nil
}

// checkLegacySources refuses a peer with a legacy source that overlaps one of
// a peer already in the registry. Names that lead to the same address are not
// seen here, as that needs the DNS.
func (r Registry) checkLegacySources(peer Peer) error {
	if peer.Legacy == nil {
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(r.peers)) {
		other := r.peers[name].Legacy
		if other == nil {
			continue
		}
		for _, source := range peer.Legacy.From {
			for _, used := range other.From {
				if source.overlaps(used) {
					return fmt.Errorf("legacy source %q of peer %q overlaps %q of peer %q", source, peer.Name, used, name)
				}
			}
		}
	}
	return nil
}

func (r Registry) addManagementCredential(peer, username, verifier string) error {
	if other, exists := r.management[username]; exists {
		return fmt.Errorf("management username %q is already used by peer %q", username, other.Peer)
	}
	r.management[username] = ManagementCredential{Peer: peer, Username: username, verifier: verifier}
	return nil
}

func (r Registry) ManagementCredential(username string) (ManagementCredential, bool) {
	credential, found := r.management[username]
	return credential, found
}

// HasInbound reports whether a peer feeds with this username.
func (r Registry) HasInbound(username string) bool {
	_, found := r.inbound[username]
	return found
}

func (r Registry) Lookup(name string) (Peer, bool) {
	peer, found := r.peers[name]
	return peer.clone(), found
}

func (r Registry) Entries() []Peer {
	entries := make([]Peer, 0, len(r.peers))
	for _, name := range slices.Sorted(maps.Keys(r.peers)) {
		entries = append(entries, r.peers[name].clone())
	}
	return entries
}

func (r Registry) WithPeer(peer Peer) (Registry, error) {
	next := make([]Peer, 0, len(r.peers)+1)
	for name, entry := range r.peers {
		if name != peer.Name {
			next = append(next, entry)
		}
	}
	return NewRegistry(append(next, peer))
}

// WithoutPeer returns the registry without the named peer.
func (r Registry) WithoutPeer(name string) (Registry, error) {
	next := make([]Peer, 0, len(r.peers))
	for entry, peer := range r.peers {
		if entry != name {
			next = append(next, peer)
		}
	}
	return NewRegistry(next)
}

// AuthenticateInbound checks an inbound peer login. An unknown username
// costs a hash too; see password.CheckLogin.
func (r Registry) AuthenticateInbound(username, secret string) (FeedIdentity, bool) {
	var verifier string
	name, exists := r.inbound[username]
	if exists {
		verifier = r.peers[name].Inbound.Verifier
	}
	if !password.CheckLogin(verifier, exists, secret) {
		return FeedIdentity{}, false
	}
	return r.peers[name].FeedIdentity(), true
}

func (p Peer) clone() Peer {
	if p.Inbound != nil {
		copy := *p.Inbound
		p.Inbound = &copy
	}
	if p.Outbound != nil {
		copy := *p.Outbound
		p.Outbound = &copy
	}
	p.Legacy = p.Legacy.clone()
	p.ManagementUsers = slices.Clone(p.ManagementUsers)
	p.PathIdentities = slices.Clone(p.PathIdentities)
	return p
}

func validate(p Peer) error {
	if !ValidName(p.Name) {
		return errors.New("peer name must start with a lowercase letter or digit and use only lowercase letters, digits, dots, dashes, or underscores")
	}
	if in := p.Inbound; in != nil {
		if !password.ValidUsername(in.Username) {
			return errors.New("invalid inbound username")
		}
		if err := password.ValidateVerifier(in.Verifier); err != nil {
			return err
		}
	}
	for _, identity := range p.PathIdentities {
		if !article.ValidPathIdentity(identity) {
			return fmt.Errorf("invalid path identity %q", identity)
		}
	}
	for _, user := range p.ManagementUsers {
		if !password.ValidUsername(user.Username) {
			return errors.New("invalid management username")
		}
		if err := password.ValidateVerifier(user.Verifier); err != nil {
			return err
		}
	}
	if out := p.Outbound; out != nil {
		switch out.TLSMode {
		case "", OutboundImplicit, OutboundStartTLS:
		default:
			return errors.New("outbound tls-mode must be implicit or starttls")
		}
		if !hostCharacters(out.TLSName) {
			return errors.New("invalid outbound TLS server name")
		}
		if err := validateQueue(out.QueueWindow, out.Connections); err != nil {
			return err
		}
		if !password.ValidUsername(out.Username) {
			return errors.New("invalid outbound username")
		}
		host, port, err := net.SplitHostPort(out.Address)
		if err != nil || host == "" || !hostCharacters(host) {
			return errors.New("outbound address must have a host and a numeric port")
		}
		if value, err := strconv.ParseUint(port, 10, 16); err != nil || value == 0 {
			return errors.New("outbound port must be in the range 1–65535")
		}
		if err := password.ValidateSecret(out.Password); err != nil {
			return err
		}
	}
	return validateLegacy(p)
}

// hostCharacters reports whether text has only visible ASCII characters, as host names
// and addresses do, so that none of them acts on a terminal or a page that shows it.
// Whether there is such a host only shows when gonn connects.
func hostCharacters(text string) bool {
	return !strings.ContainsFunc(text, func(r rune) bool { return r <= ' ' || r > '~' })
}

func validateQueue(window time.Duration, connections Connections) error {
	if window < 0 {
		return errors.New("outbound queue-window must be positive")
	}
	if connections < 0 || connections > MaxConnections {
		return ErrConnections
	}
	return nil
}

func ValidName(name string) bool {
	if len(name) == 0 || len(name) > 128 || !alphanumeric(rune(name[0])) {
		return false
	}
	for _, ch := range name {
		if !alphanumeric(ch) && ch != '.' && ch != '-' && ch != '_' {
			return false
		}
	}
	return true
}

func alphanumeric(ch rune) bool {
	return ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9'
}
