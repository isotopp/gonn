package main

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/peers"
)

func peerLegacyCommand(site *string) *cobra.Command {
	legacy := &cobra.Command{
		Use:   "legacy",
		Short: "Configure feeds without TLS and login",
		Long: "Configure feeds with a peer that has neither TLS nor a login, as INN sites\n" +
			"feed each other. gonn knows the peer by its address. Anyone on the way can\n" +
			"read and change such a feed, so prefer gonn peer inbound and outbound.",
	}
	inbound := &cobra.Command{Use: "inbound", Short: "Configure where a legacy peer feeds this site from"}
	inbound.AddCommand(
		legacySetCommand(site, "inbound", &cobra.Command{
			Use:   "set <peer> <host|address|network>...",
			Short: "Set the hosts, addresses and networks the peer connects from",
			Long: "Set the host names, addresses and networks the peer connects from, in place\n" +
				"of those it had. A network is at most a /24 for IPv4 and a /64 for IPv6.",
			Args: cobra.MinimumNArgs(2),
		}, "from"),
		legacyRemoveCommand(site, "inbound", "its feed is refused"),
	)
	outbound := &cobra.Command{Use: "outbound", Short: "Configure the feed to a legacy peer"}
	set := legacySetCommand(site, "outbound", &cobra.Command{
		Use:   "set <peer> <host[:port]>",
		Short: "Set where to feed the peer",
		Long: fmt.Sprintf("Set where to feed the peer, on port %d if none is given. With only the peer,\n"+
			"change the options given and keep the host and port.", peers.DefaultLegacyPort),
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.RangeArgs(1, 2)(cmd, args); err != nil {
				return err
			}
			if len(args) == 1 && !cmd.Flags().Changed("connections") && !cmd.Flags().Changed("path-identity") && !cmd.Flags().Changed("paused") {
				return errors.New("nothing to change: give an option, or the host")
			}
			return nil
		},
	}, "address")
	set.Flags().String("connections", "", connectionsUsage)
	set.Flags().Bool("paused", false, pausedUsage)
	outbound.AddCommand(set, legacyRemoveCommand(site, "outbound", "delivery stops; the queue is kept"))
	legacy.AddCommand(inbound, outbound)
	return legacy
}

// legacySetCommand completes a set command. It sends each argument after the
// peer as the named setting, and each option that is given under its own name.
func legacySetCommand(site *string, direction string, set *cobra.Command, setting string) *cobra.Command {
	var pathIdentities []string
	set.RunE = func(cmd *cobra.Command, args []string) error {
		request := control.Request{Action: "peer.legacy." + direction + ".set", Args: []string{args[0]}}
		for _, value := range args[1:] {
			request.Args = append(request.Args, setting, value)
		}
		if connections := cmd.Flags().Lookup("connections"); connections != nil && connections.Changed {
			request.Args = append(request.Args, "connections", connections.Value.String())
		}
		if paused := cmd.Flags().Lookup("paused"); paused != nil && paused.Changed {
			request.Args = append(request.Args, "paused", paused.Value.String())
		}
		for _, identity := range pathIdentities {
			request.Args = append(request.Args, "path-identity", identity)
		}
		return runControlCommand(cmd, *site, request)
	}
	set.Flags().StringArrayVar(&pathIdentities, "path-identity", nil, pathIdentityUsage)
	return set
}

func legacyRemoveCommand(site *string, direction, loses string) *cobra.Command {
	return asks(&cobra.Command{
		Use:   "remove <peer>",
		Short: "Remove the legacy " + direction + " feed",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "peer.legacy." + direction + ".remove", Args: args})
		},
	}, says("Remove the legacy "+direction+" feed of peer %s ("+loses+")"))
}
