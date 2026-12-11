package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"gonn/internal/groups"
	"gonn/internal/peers"
	"gonn/internal/sitefile"
)

const (
	peerAllowedFile   = "allowed.yaml"
	peerRequestedFile = "requested.yaml"
	peerEffectiveFile = "effective.yaml"
)

type subscriptionPatterns struct {
	Groups string `yaml:"groups"`
}

type effectiveSubscriptionFile struct {
	Allowed   string `yaml:"allowed" json:"allowed"`
	Requested string `yaml:"requested" json:"requested"`
}

type subscriptionView struct {
	Allowed   string                    `yaml:"allowed" json:"allowed"`
	Requested string                    `yaml:"requested" json:"requested"`
	Effective effectiveSubscriptionFile `yaml:"effective" json:"effective"`
}

func subscriptionCommand(site *string) *cobra.Command {
	subscription := &cobra.Command{Use: "subscription", Short: "Manage peer subscriptions"}
	subscription.AddCommand(
		&cobra.Command{
			Use:   "show <peer>",
			Short: "Show the allowed, requested, and effective subscription",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, controlRequest{Action: "peer.subscription.show", Args: args})
			},
		},
		editSubscriptionCommand(site, "limit", "Set the peer's allowed group patterns"),
		editSubscriptionCommand(site, "request", "Set the peer's requested group patterns"),
	)
	return subscription
}

func editSubscriptionCommand(site *string, action, description string) *cobra.Command {
	return &cobra.Command{
		Use:   action + " <peer> <patterns>",
		Short: description,
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runControlCommand(cmd, *site, controlRequest{Action: "peer.subscription." + action, Args: args})
		},
	}
}

func (s *controlServer) showSubscription(args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a peer name")
	}
	subscription, found := s.peers.Subscription(args[0])
	if !found {
		return "", fmt.Errorf("unknown peer %q", args[0])
	}
	doc, err := yaml.Marshal(viewOfSubscription(subscription))
	return string(doc), err
}

func viewOfSubscription(subscription peers.Subscription) subscriptionView {
	return subscriptionView{
		Allowed: subscription.Allowed, Requested: subscription.Requested,
		Effective: effectiveFile(subscription.Effective),
	}
}

func (s *controlServer) updateSubscription(args []string, setAllowed bool) (string, error) {
	if len(args) != 2 {
		return "", errors.New("expected a peer name and group patterns")
	}
	peer, found := s.peers.Lookup(args[0])
	if !found {
		return "", fmt.Errorf("unknown peer %q", args[0])
	}
	dir := filepath.Join(sitefile.Path(s.site, s.cfg.Paths.Peers), peer.Name)
	var allowed, requested string
	var err error
	if setAllowed {
		allowed = args[1]
		requested, err = readSubscriptionPatterns(dir, peerRequestedFile)
	} else {
		requested = args[1]
		allowed, err = readSubscriptionPatterns(dir, peerAllowedFile)
	}
	if err != nil {
		return "", err
	}
	effective, err := peers.CompileEffectiveSubscription(allowed, requested)
	if err != nil {
		return "", err
	}
	subscription := peers.Subscription{Allowed: allowed, Requested: requested, Effective: effective}
	if err := s.storeSubscriptionLocked(peer, subscription, setAllowed); err != nil {
		return "", err
	}
	return peer.Name + "\n", nil
}

// storeSubscriptionLocked publishes a previously validated update. Both local
// control and HTTPS writes hold the daemon lock through publication.
func (s *controlServer) storeSubscriptionLocked(peer peers.Peer, subscription peers.Subscription, setAllowed bool) error {
	peer.Subscription = subscription
	next, err := s.peers.WithPeer(peer)
	if err != nil {
		return err
	}
	dir := filepath.Join(sitefile.Path(s.site, s.cfg.Paths.Peers), peer.Name)
	if err := ensurePeerSubscriptionFiles(dir); err != nil {
		return err
	}
	filename, patterns := peerRequestedFile, subscription.Requested
	if setAllowed {
		filename, patterns = peerAllowedFile, subscription.Allowed
	}

	// Publish the source first. If publication is interrupted in the middle,
	// the previous complete effective file still controls routing.
	if err := sitefile.ReplaceYAML(filepath.Join(dir, filename), subscriptionPatterns{Groups: patterns}); err != nil {
		return err
	}
	if err := writeEffectiveSubscription(dir, subscription.Effective); err != nil {
		return err
	}
	s.publishPeerRegistry(next)
	return nil
}

func readPeerSubscription(dir string, recompute bool) (peers.Subscription, error) {
	if !recompute {
		return readCommittedSubscription(dir)
	}
	allowed, err := readSubscriptionPatterns(dir, peerAllowedFile)
	if err != nil {
		return peers.Subscription{}, err
	}
	requested, err := readSubscriptionPatterns(dir, peerRequestedFile)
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
	filename := filepath.Join(dir, peerEffectiveFile)
	persisted, err := readSubscriptionYAML[effectiveSubscriptionFile](filename)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return peers.Subscription{}, err
	}
	effective, err := peers.CompileEffectiveSubscription(persisted.Allowed, persisted.Requested)
	if err != nil {
		return peers.Subscription{}, fmt.Errorf("%s: %w", filename, err)
	}
	return peers.Subscription{
		Allowed:   subscriptionSourceForDisplay(dir, peerAllowedFile, persisted.Allowed),
		Requested: subscriptionSourceForDisplay(dir, peerRequestedFile, persisted.Requested),
		Effective: effective,
	}, nil
}

func subscriptionSourceForDisplay(dir, name, committed string) string {
	source, err := readSubscriptionYAML[subscriptionPatterns](filepath.Join(dir, name))
	if err != nil {
		return committed
	}
	if _, err := groups.Compile(source.Groups); err != nil {
		return committed
	}
	return source.Groups
}

func readSubscriptionPatterns(dir, name string) (string, error) {
	patterns, err := readSubscriptionYAML[subscriptionPatterns](filepath.Join(dir, name))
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
		{peerAllowedFile, subscriptionPatterns{}},
		{peerRequestedFile, subscriptionPatterns{}},
		{peerEffectiveFile, effectiveSubscriptionFile{}},
	}
}

func ensurePeerSubscriptionFiles(dir string) error {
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

func publishReloadedSubscriptions(root string, registry peers.Registry) error {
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
			if file.name == peerEffectiveFile {
				file.value = effectiveFile(peer.Subscription.Effective)
			} else if err == nil {
				continue
			}
			pending, err := sitefile.StageYAML(path, file.value)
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

func effectiveFile(policy peers.EffectiveSubscription) effectiveSubscriptionFile {
	allowed, requested := policy.Patterns()
	return effectiveSubscriptionFile{Allowed: allowed, Requested: requested}
}

func writeEffectiveSubscription(dir string, policy peers.EffectiveSubscription) error {
	return sitefile.ReplaceYAML(filepath.Join(dir, peerEffectiveFile), effectiveFile(policy))
}
