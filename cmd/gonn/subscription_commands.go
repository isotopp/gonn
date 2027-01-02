package main

import (
	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/management"
)

func subscriptionCommand(site *string) *cobra.Command {
	subscription := &cobra.Command{Use: "subscription", Short: "Manage peer subscriptions"}
	subscription.AddCommand(
		&cobra.Command{
			Use:   "show <peer>",
			Short: "Show the allowed, requested, and effective subscription",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "peer.subscription.show", Args: args})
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
			return runControlCommand(cmd, *site, control.Request{Action: "peer.subscription." + action, Args: args})
		},
	}
}

// updateSubscription requires the daemon's mutex, which it holds through
// the publication of the registry.
func (s *daemon) updateSubscription(args []string, setAllowed bool) (string, error) {
	next, out, err := management.UpdateSubscription(s.peerRoot(), s.peers, args, setAllowed)
	if err != nil {
		return "", err
	}
	s.publishPeerRegistry(next)
	return out, nil
}
