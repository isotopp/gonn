package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"gonn/internal/password"
	"gonn/internal/peers"
)

func peerUserCommand(site *string) *cobra.Command {
	user := &cobra.Command{Use: "user", Short: "Manage dedicated subscription logins"}
	user.AddCommand(
		peerUserPasswordCommand(site, "add", "Provision a subscription-only login"),
		peerUserPasswordCommand(site, "rotate", "Replace the password for a subscription login"),
		&cobra.Command{
			Use:   "remove <peer> <username>",
			Short: "Revoke a subscription-only login",
			Args:  cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, controlRequest{Action: "peer.user.remove", Args: args})
			},
		},
		&cobra.Command{
			Use:   "list <peer>",
			Short: "List dedicated subscription usernames",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, controlRequest{Action: "peer.user.list", Args: args})
			},
		},
	)
	return user
}

func peerUserPasswordCommand(site *string, action, description string) *cobra.Command {
	var passwordFile string
	command := &cobra.Command{
		Use:   action + " <peer> <username>",
		Short: description,
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			secret, err := readPassword(cmd, passwordFile)
			if err != nil {
				return err
			}
			return runControlCommand(cmd, *site, controlRequest{Action: "peer.user." + action, Args: append(args, secret)})
		},
	}
	command.Flags().StringVar(&passwordFile, "password-file", "", "read the password from a file, or use - for standard input")
	return command
}

func (s *controlServer) setPeerUser(args []string, create bool) (string, error) {
	if len(args) != 3 {
		return "", errors.New("expected a peer, username, and password")
	}
	peer, exists := s.peers.Lookup(args[0])
	if !exists {
		return "", fmt.Errorf("unknown peer %q", args[0])
	}
	username := args[1]
	index := peerUserIndex(peer, username)
	if create && index >= 0 {
		return "", fmt.Errorf("peer user %q already exists", username)
	}
	if !create && index < 0 {
		return "", fmt.Errorf("unknown peer user %q", username)
	}
	verifier, err := password.Hash(args[2])
	if err != nil {
		return "", err
	}
	user := peers.ManagementUser{Username: username, Verifier: verifier}
	if create {
		peer.ManagementUsers = append(peer.ManagementUsers, user)
	} else {
		peer.ManagementUsers[index] = user
	}
	return s.savePeer(peer)
}

func (s *controlServer) removePeerUser(args []string) (string, error) {
	if len(args) != 2 {
		return "", errors.New("expected a peer and username")
	}
	peer, exists := s.peers.Lookup(args[0])
	if !exists {
		return "", fmt.Errorf("unknown peer %q", args[0])
	}
	index := peerUserIndex(peer, args[1])
	if index < 0 {
		return "", fmt.Errorf("unknown peer user %q", args[1])
	}
	peer.ManagementUsers = slices.Delete(peer.ManagementUsers, index, index+1)
	return s.savePeer(peer)
}

func (s *controlServer) listPeerUsers(args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a peer name")
	}
	peer, exists := s.peers.Lookup(args[0])
	if !exists {
		return "", fmt.Errorf("unknown peer %q", args[0])
	}
	var names []string
	for _, user := range peer.ManagementUsers {
		names = append(names, user.Username+"\n")
	}
	slices.Sort(names)
	return strings.Join(names, ""), nil
}

func peerUserIndex(peer peers.Peer, username string) int {
	return slices.IndexFunc(peer.ManagementUsers, func(user peers.ManagementUser) bool {
		return user.Username == username
	})
}
