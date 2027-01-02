package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/term"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/password"
	"github.com/isotopp/gonn/internal/peers"
)

func peerCommand(site *string) *cobra.Command {
	peer := &cobra.Command{Use: "peer", Short: "Manage transit peers"}
	peer.AddCommand(
		withJSONOutput(&cobra.Command{
			Use:   "list",
			Short: "List peers and their configured feed directions",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runStructuredCommand[management.PeerList](cmd, *site, control.Request{Action: "peer.list"})
			},
		}),
		withJSONOutput(&cobra.Command{
			Use:   "status <peer>",
			Short: "Show the configured feed directions for a peer",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runStructuredCommand[management.PeerStatus](cmd, *site, control.Request{Action: "peer.status", Args: args})
			},
		}),
		peerFlowCommand(site, "pause", "Pause a peer's transit traffic"),
		peerFlowCommand(site, "resume", "Resume a peer's transit traffic"),
		&cobra.Command{
			Use:   "spam <peer> <report|check>",
			Short: "Have the spam filter only report a peer's articles, or check them as set",
			Long: `With report, the spam filter drops no article of the peer, whatever its checks
say, and only reports what it finds. With check, which is the default, the
modes of the checks hold. "gonn peer status" shows the setting.`,
			Args: cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "peer.spam", Args: args})
			},
		},
		asks(&cobra.Command{
			Use:   "purge <peer>",
			Short: "Discard a peer's waiting outbound work",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "peer.purge", Args: args})
			},
		}, func(cmd *cobra.Command, args []string) (string, error) {
			waiting, _, err := peerWork(cmd, *site, args[0])
			return purgeQuestion(args[0], waiting), err
		}),
		asks(&cobra.Command{
			Use:   "remove <peer>",
			Short: "Remove a peer, discarding its queue and keeping its directory",
			Long: "Remove a peer: drop it from the registry, end its sessions and transfers\n" +
				"at once, delete its queue with the articles waiting for it, and move\n" +
				"peers/<peer>/ to peers/.removed/<peer>-<UTC time>/. If the queue cannot be\n" +
				"deleted, the peer is removed all the same, and the error names the file. To\n" +
				"restore its agreements and subscription, move the directory back and run\n" +
				"gonn reload.",
			Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "peer.remove", Args: args})
			},
		}, func(cmd *cobra.Command, args []string) (string, error) {
			waiting, inTransfer, err := peerWork(cmd, *site, args[0])
			return removeQuestion(args[0], waiting, inTransfer), err
		}),
		peerDirectionCommand(site, "inbound", "set <peer> <username>", 2),
		peerDirectionCommand(site, "outbound", "set <peer> <host:port> <username>", 3),
		peerLegacyCommand(site),
		subscriptionCommand(site),
		peerUserCommand(site),
	)
	return peer
}

// The web admin app asks in the same words. Its tests take them from an example that
// TestTheExampleOfThePeerQuestions compares with these.

func purgeQuestion(peer string, waiting int64) string {
	return fmt.Sprintf("Discard the %d articles waiting for peer %s (transfers in progress finish)", waiting, peer)
}

func removeQuestion(peer string, waiting, inTransfer int64) string {
	return fmt.Sprintf("Remove peer %s, discard its %d waiting articles and %d in transfer, and move peers/%s/ to peers/.removed/",
		peer, waiting, inTransfer, peer)
}

func peerFlowCommand(site *string, name, description string) *cobra.Command {
	return &cobra.Command{
		Use:   name + " <peer> [inbound|outbound|all]",
		Short: description,
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "peer." + name, Args: args})
		},
	}
}

// The help of options that agreements with a login and legacy ones share.
const pathIdentityUsage = "a name the peer puts in Path, repeatable; replaces the list, and an empty value clears it (default: the peer name)"

const pausedUsage = "pause the feed with this change, so that a new one sends nothing before gonn peer resume"

var connectionsUsage = fmt.Sprintf("the largest `number` of connections to open to the peer, 1 to %d (default %d)", peers.MaxConnections, peers.DefaultConnections)

func peerDirectionCommand(site *string, direction, setUsage string, setArgCount int) *cobra.Command {
	var passwordPath, mode, ca, serverName, connections string
	var pathIdentities []string
	var paused bool
	cmd := &cobra.Command{Use: direction, Short: "Configure " + direction + " transit"}
	set := &cobra.Command{
		Use:   setUsage,
		Short: "Configure the agreement or rotate its credentials",
		Args:  cobra.ExactArgs(setArgCount),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == setArgCount {
				secret, err := readPassword(cmd, passwordPath)
				if err != nil {
					return err
				}
				args = append(args, secret)
			} else {
				// Only the peer: empty arguments keep what the agreement has.
				args = append(args, "", "", "")
			}
			for _, option := range []struct{ name, value string }{
				{"tls-mode", mode}, {"tls-ca", ca}, {"tls-name", serverName}, {"connections", connections},
			} {
				if cmd.Flags().Changed(option.name) {
					args = append(args, option.name, option.value)
				}
			}
			if cmd.Flags().Changed("paused") {
				args = append(args, "paused", strconv.FormatBool(paused)) // The daemon says what ends a pause.
			}
			if cmd.Flags().Changed("path-identity") {
				for _, identity := range pathIdentities {
					args = append(args, "path-identity", identity)
				}
			}
			return runControlCommand(cmd, *site, control.Request{
				Action: "peer." + direction + ".set",
				Args:   args,
			})
		},
	}
	set.Flags().StringVar(&passwordPath, "password-file", "", "read the password from a file, or use - for standard input")
	set.Flags().StringArrayVar(&pathIdentities, "path-identity", nil, pathIdentityUsage)
	if direction == "outbound" {
		set.Long = "Configure the agreement or rotate its credentials. With only the peer,\n" +
			"change the options given and keep the address, username and password."
		set.Args = outboundSetArgs
		set.Flags().StringVar(&connections, "connections", "", connectionsUsage)
		set.Flags().BoolVar(&paused, "paused", false, pausedUsage)
		set.Flags().StringVar(&mode, "tls-mode", "", "peer transport: implicit (default) or starttls")
		set.Flags().StringVar(&ca, "tls-ca", "", "site-relative or absolute PEM trust bundle")
		set.Flags().StringVar(&serverName, "tls-name", "", "verified TLS name (defaults to the address host)")
	}
	loses := "its sessions close and its login is refused"
	if direction == "outbound" {
		loses = "delivery stops; the queue is kept"
	}
	cmd.AddCommand(set, asks(&cobra.Command{
		Use:   "remove <peer>",
		Short: "Remove the " + direction + " agreement",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "peer." + direction + ".remove", Args: args})
		},
	}, says("Remove the "+direction+" agreement of peer %s ("+loses+")")))
	return cmd
}

// outboundSetArgs takes a peer, address and username, or an existing peer
// alone with at least one option to change.
func outboundSetArgs(cmd *cobra.Command, args []string) error {
	changes := false
	cmd.LocalNonPersistentFlags().VisitAll(func(flag *pflag.Flag) { changes = changes || flag.Changed })
	switch {
	case len(args) == 2:
		return errors.New("expected both the address and the username, or neither")
	case len(args) != 1:
		return cobra.ExactArgs(3)(cmd, args)
	case cmd.Flags().Changed("password-file"):
		return errors.New("--password-file needs the address and the username")
	case !changes:
		return errors.New("nothing to change: give an option, or the address and the username")
	}
	return nil
}

func readPassword(cmd *cobra.Command, path string) (string, error) {
	reader := cmd.InOrStdin()
	var data []byte
	var err error
	switch path {
	case "":
		f, isFile := reader.(*os.File)
		if !isFile || !term.IsTerminal(int(f.Fd())) {
			return "", errors.New("password input requires a terminal or --password-file")
		}
		fmt.Fprint(cmd.ErrOrStderr(), "Password: ")
		data, err = term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(cmd.ErrOrStderr())
	case "-":
		data, err = readPasswordLine(reader)
	default:
		file, err := os.Open(path)
		if err != nil {
			return "", err
		}
		defer file.Close()
		data, err = readPasswordLine(file)
		if err != nil {
			return "", err
		}
	}
	if err != nil {
		return "", err
	}
	defer clear(data)
	secret := string(data)
	return secret, password.ValidateSecret(secret)
}

func readPasswordLine(reader io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, password.MaxLength+3))
	if err != nil {
		return nil, err
	}
	if bytes.HasSuffix(data, []byte("\n")) {
		data = bytes.TrimSuffix(data[:len(data)-1], []byte("\r"))
	}
	return data, nil
}
