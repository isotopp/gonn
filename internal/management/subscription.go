package management

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/sitefile"
)

// The subscription files in each peer's directory: the operator's limit,
// the peer's request, and the effective subscription committed from both.
const (
	PeerAllowedFile   = "allowed.yaml"
	PeerRequestedFile = "requested.yaml"
	PeerEffectiveFile = "effective.yaml"
)

// SubscriptionPatterns is the content of the allowed and requested files.
type SubscriptionPatterns struct {
	Groups string `yaml:"groups"`
}

// EffectiveSubscriptionFile is the content of the effective file.
type EffectiveSubscriptionFile struct {
	Allowed   string `yaml:"allowed" json:"allowed"`
	Requested string `yaml:"requested" json:"requested"`
}

// SubscriptionView is a subscription as the subscription commands and the
// HTTPS API show it.
type SubscriptionView struct {
	Allowed   string                    `yaml:"allowed" json:"allowed"`
	Requested string                    `yaml:"requested" json:"requested"`
	Effective EffectiveSubscriptionFile `yaml:"effective" json:"effective"`
}

// ShowSubscription reports the allowed, requested and effective
// subscription of the peer named in args, as YAML.
func ShowSubscription(registry peers.Registry, args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a peer name")
	}
	subscription, found := registry.Subscription(args[0])
	if !found {
		return "", fmt.Errorf("unknown peer %q", args[0])
	}
	doc, err := yaml.Marshal(viewOfSubscription(subscription))
	return string(doc), err
}

func viewOfSubscription(subscription peers.Subscription) SubscriptionView {
	return SubscriptionView{
		Allowed: subscription.Allowed, Requested: subscription.Requested,
		Effective: effectiveFile(subscription.Effective),
	}
}

// UpdateSubscription sets the allowed (setAllowed) or requested group
// patterns of the peer named in args to the patterns in args, writes the
// peer's subscription files under root, the directory of the peer
// directories, and returns the registry for the caller to publish.
func UpdateSubscription(root string, registry peers.Registry, args []string, setAllowed bool) (peers.Registry, string, error) {
	if len(args) != 2 {
		return peers.Registry{}, "", errors.New("expected a peer name and group patterns")
	}
	peer, found := registry.Lookup(args[0])
	if !found {
		return peers.Registry{}, "", fmt.Errorf("unknown peer %q", args[0])
	}
	dir := filepath.Join(root, peer.Name)
	var allowed, requested string
	var err error
	if setAllowed {
		allowed = args[1]
		requested, err = readSubscriptionPatterns(dir, PeerRequestedFile)
	} else {
		requested = args[1]
		allowed, err = readSubscriptionPatterns(dir, PeerAllowedFile)
	}
	if err != nil {
		return peers.Registry{}, "", err
	}
	effective, err := peers.CompileEffectiveSubscription(allowed, requested)
	if err != nil {
		return peers.Registry{}, "", err
	}
	subscription := peers.Subscription{Allowed: allowed, Requested: requested, Effective: effective}
	next, err := storeSubscription(root, registry, peer, subscription, setAllowed)
	if err != nil {
		return peers.Registry{}, "", err
	}
	return next, peer.Name + "\n", nil
}

// storeSubscription writes a previously validated update and returns the
// registry for the caller to publish. It writes nothing if the file that it
// changes has changes that are not loaded. Both local control and HTTPS writes
// hold the daemon lock through publication.
func storeSubscription(root string, registry peers.Registry, peer peers.Peer, subscription peers.Subscription, setAllowed bool) (peers.Registry, error) {
	filename, before, patterns := PeerRequestedFile, peer.Subscription.Requested, subscription.Requested
	if setAllowed {
		filename, before, patterns = PeerAllowedFile, peer.Subscription.Allowed, subscription.Allowed
	}
	peer.Subscription = subscription
	next, err := registry.WithPeer(peer)
	if err != nil {
		return peers.Registry{}, err
	}
	dir := filepath.Join(root, peer.Name)
	path := filepath.Join(dir, filename)
	if err := sitefile.CheckLoaded(path, func() (bool, error) {
		// As at the start, patterns that are not valid do not count, and a new
		// value repairs them. An edit to what is saved now is not lost.
		file := subscriptionSourceForDisplay(dir, filename, before)
		return file == before || file == patterns, nil
	}); err != nil {
		return peers.Registry{}, err
	}
	if err := ensureSubscriptionFiles(dir); err != nil {
		return peers.Registry{}, err
	}

	// Publish the source first. If publication is interrupted in the middle,
	// the previous complete effective file still controls routing.
	if err := sitefile.UpdateYAML(path, SubscriptionPatterns{Groups: patterns}); err != nil {
		return peers.Registry{}, err
	}
	if err := writeEffectiveSubscription(dir, subscription.Effective); err != nil {
		return peers.Registry{}, err
	}
	return next, nil
}

// readSubscription reads the subscription of the peer whose directory is
// dir. Without recompute it is the committed effective file, shown with the
// source patterns where they are still valid; with recompute, the effective
// subscription is compiled again from the source files.
func readSubscription(dir string, recompute bool) (peers.Subscription, error) {
	if !recompute {
		return readCommittedSubscription(dir)
	}
	allowed, err := readSubscriptionPatterns(dir, PeerAllowedFile)
	if err != nil {
		return peers.Subscription{}, err
	}
	requested, err := readSubscriptionPatterns(dir, PeerRequestedFile)
	if err != nil {
		return peers.Subscription{}, err
	}
	effective, err := peers.CompileEffectiveSubscription(allowed, requested)
	if err != nil {
		return peers.Subscription{}, fmt.Errorf("peer subscriptions in %s: %w", dir, err)
	}
	return peers.Subscription{Allowed: allowed, Requested: requested, Effective: effective}, nil
}

func readCommittedSubscription(dir string) (peers.Subscription, error) {
	filename := filepath.Join(dir, PeerEffectiveFile)
	persisted, err := readSubscriptionYAML[EffectiveSubscriptionFile](filename)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return peers.Subscription{}, err
	}
	effective, err := peers.CompileEffectiveSubscription(persisted.Allowed, persisted.Requested)
	if err != nil {
		return peers.Subscription{}, fmt.Errorf("%s: %w", filename, err)
	}
	return peers.Subscription{
		Allowed:   subscriptionSourceForDisplay(dir, PeerAllowedFile, persisted.Allowed),
		Requested: subscriptionSourceForDisplay(dir, PeerRequestedFile, persisted.Requested),
		Effective: effective,
	}, nil
}

func subscriptionSourceForDisplay(dir, name, committed string) string {
	source, err := readSubscriptionYAML[SubscriptionPatterns](filepath.Join(dir, name))
	if err != nil {
		return committed
	}
	if _, err := groups.Compile(source.Groups); err != nil {
		return committed
	}
	return source.Groups
}

func readSubscriptionPatterns(dir, name string) (string, error) {
	patterns, err := readSubscriptionYAML[SubscriptionPatterns](filepath.Join(dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return patterns.Groups, err
}

func readSubscriptionYAML[T any](filename string) (T, error) {
	var empty T
	info, err := os.Lstat(filename)
	if err != nil {
		return empty, err
	}
	if !info.Mode().IsRegular() {
		return empty, fmt.Errorf("%s must be a regular file", filename)
	}
	file, err := os.Open(filename)
	if err != nil {
		return empty, err
	}
	defer file.Close()

	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	var doc *T
	if err := decoder.Decode(&doc); err != nil {
		return empty, fmt.Errorf("%s: %w", filename, err)
	}
	if doc == nil {
		return empty, fmt.Errorf("%s must contain a subscription mapping", filename)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return empty, fmt.Errorf("%s must contain one subscription document", filename)
	}
	return *doc, nil
}

type subscriptionFile struct {
	name  string
	value any
}

func defaultPeerSubscriptionFiles() []subscriptionFile {
	return []subscriptionFile{
		{PeerAllowedFile, SubscriptionPatterns{}},
		{PeerRequestedFile, SubscriptionPatterns{}},
		{PeerEffectiveFile, EffectiveSubscriptionFile{}},
	}
}

// ensureSubscriptionFiles creates the subscription files missing from the
// peer directory dir, empty.
func ensureSubscriptionFiles(dir string) error {
	for _, file := range defaultPeerSubscriptionFiles() {
		path := filepath.Join(dir, file.name)
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			if err := sitefile.ReplaceYAML(path, file.value); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	return nil
}

// PublishReloadedSubscriptions writes the effective file of every peer in
// registry, and creates missing source files, under root, the directory of
// the peer directories. All files are staged before the first is published.
func PublishReloadedSubscriptions(root string, registry peers.Registry) error {
	var staged []sitefile.StagedFile
	defer func() {
		for _, file := range staged {
			file.Discard()
		}
	}()
	for _, peer := range registry.Entries() {
		for _, file := range defaultPeerSubscriptionFiles() {
			path := filepath.Join(root, peer.Name, file.name)
			info, err := os.Lstat(path)
			switch {
			case err == nil && !info.Mode().IsRegular():
				return fmt.Errorf("%s must be a regular file", path)
			case err != nil && !errors.Is(err, os.ErrNotExist):
				return err
			}
			// gonn generates the effective file and rewrites it whole; the
			// source files are the operator's and are only created here.
			stage := sitefile.StageUpdateYAML
			if file.name == PeerEffectiveFile {
				file.value = effectiveFile(peer.Subscription.Effective)
				stage = sitefile.StageYAML
			} else if err == nil {
				continue
			}
			pending, err := stage(path, file.value)
			if err != nil {
				return err
			}
			staged = append(staged, pending)
		}
	}
	// Each rename commits one complete file. Pre-staging leaves all existing
	// snapshots intact if any destination fails validation or staging.
	for _, file := range staged {
		if err := file.Publish(); err != nil {
			return err
		}
	}
	return nil
}

func effectiveFile(policy peers.EffectiveSubscription) EffectiveSubscriptionFile {
	allowed, requested := policy.Patterns()
	return EffectiveSubscriptionFile{Allowed: allowed, Requested: requested}
}

func writeEffectiveSubscription(dir string, policy peers.EffectiveSubscription) error {
	return sitefile.ReplaceYAML(filepath.Join(dir, PeerEffectiveFile), effectiveFile(policy))
}
