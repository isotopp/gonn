package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/keysource"
	"github.com/isotopp/gonn/internal/pgpcontrol"
)

func controlKeyCommand(site *string) *cobra.Command {
	command := &cobra.Command{
		Use:   "key",
		Short: "Manage the keys that sign group control messages",
		Long: `Manage the public keys that sign group control messages. Each key has a
list of group patterns, the groups that it is good for, and is on or off.
The keys are kept in control-keys.gpg and control-keys.yaml in the site
directory.

<key> is the fingerprint, or at least eight digits from the start or end
of it.`,
	}
	list := withJSONOutput(&cobra.Command{
		Use:   "list",
		Short: "List the keys with their groups",
		Long: "List the keys, one per line: fingerprint, on or off, group patterns, type,\n" +
			"date and user IDs, separated by tabs. The user IDs are what the owner of the\n" +
			"key wrote, and prove nothing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runStructuredCommand[controlkeys.List](cmd, *site, control.Request{Action: "controlkey.list"})
		},
	})
	change := func(use, short, action string, args int) *cobra.Command {
		return &cobra.Command{
			Use:   use,
			Short: short,
			Args:  cobra.ExactArgs(args),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: action, Args: args})
			},
		}
	}
	defaults := change("defaults", "Install the keys that come with gonn, unless they are there", "controlkey.defaults", 0)
	defaults.Long = `Install the keys that come with gonn, as gonn init does for a new site: those
of the Big 8 and of de.* switched on, and those of at.*, fr.*, nl.* and us.*
switched off. A key that is there keeps its patterns and stays off if it is
off. A default key that was removed comes back, so switch it off instead to do
without it.`
	remove := asks(change("remove <key>", "Remove a key", "controlkey.remove", 1), func(cmd *cobra.Command, args []string) (string, error) {
		key, err := findControlKey(cmd, *site, args[0])
		return fmt.Sprintf("Remove key %s", key), err
	})
	command.AddCommand(list, controlKeyImportCommand(site),
		change("pattern <key> <patterns>", "Change the groups a key is good for", "controlkey.pattern", 2),
		change("enable <key>", "Switch a key on", "controlkey.enable", 1),
		change("disable <key>", "Switch a key off, but keep it", "controlkey.disable", 1),
		remove, defaults, controlKeyRefreshCommand(site))
	return command
}

func controlKeyRefreshCommand(site *string) *cobra.Command {
	var accept string
	command := withJSONOutput(&cobra.Command{
		Use:   "refresh",
		Short: "Fetch the keys again from where they are published",
		Long: `Fetch the published copies of the keys that come with gonn, over HTTPS from the
addresses in the program, and add what is new in them: user IDs, an end date, or
a revocation. The groups of a key stay, and whether it is on. Nothing that the
site knows is lost.

A new key for a hierarchy is shown and not installed. Compare its fingerprint and
type with what the hierarchy publishes. On a terminal, the command then asks
whether to install it. In a script, name it with --accept. The new key gets the groups of
the old one, which stays until you switch it off.`,
		Args: cobra.NoArgs,
	})
	command.Flags().StringVar(&accept, "accept", "", "install the new key with this fingerprint")
	command.RunE = func(cmd *cobra.Command, _ []string) error {
		if accept != "" && selectedOutput(cmd) == outputJSON {
			return usageErrorf("--accept does not go with --output json")
		}
		refresh, err := structuredReply[controlkeys.Refresh](cmd, *site, control.Request{Action: "controlkey.refresh"})
		if err != nil {
			return err
		}
		if err := printReply(cmd, refresh); err != nil || selectedOutput(cmd) == outputJSON {
			return err
		}
		accept = strings.ToUpper(strings.Join(strings.Fields(accept), ""))
		found := false
		for _, old := range refresh.Keys {
			for _, offered := range old.New {
				if accept == "" {
					if !canAsk(cmd) {
						continue
					}
					err := confirm(cmd, false, func() (string, error) {
						return fmt.Sprintf("Old key: %s, %s\nNew key: %s, %s\nLet the new key sign control messages for %s too", old.Key.Fingerprint, old.Key.Type,
							offered.Key.Fingerprint, offered.Key.Type, offered.Key.Pattern), nil
					})
					if errors.Is(err, errNotConfirmed) {
						continue
					} else if err != nil {
						return err
					}
				} else if accept != offered.Key.Fingerprint {
					continue
				}
				found = true
				if err := runControlCommand(cmd, *site, control.Request{Action: "controlkey.import",
					Args: []string{offered.File, offered.Key.Pattern, offered.Shown}}); err != nil {
					return err
				}
			}
		}
		if accept != "" && !found {
			return fmt.Errorf("no new key %s is published; none was installed", accept)
		}
		return nil
	}
	return command
}

func controlKeyImportCommand(site *string) *cobra.Command {
	var pattern string
	command := &cobra.Command{
		Use:   "import <file>",
		Short: "Add a key from a file, for the groups in --pattern",
		Long: `Add the public key in a file, or in standard input if <file> is -, and switch
it on. The file has one key, in text form (BEGIN PGP PUBLIC KEY BLOCK) or
binary. On a terminal, the command shows the key and asks first.

Compare the fingerprint, and the type too, with what the hierarchy
publishes: the user ID proves nothing. The patterns are those of
subscriptions, such as de.* or comp.*,misc.*; "*" is refused.`,
		Args: cobra.ExactArgs(1),
	}
	command.Flags().StringVar(&pattern, "pattern", "", "the groups that the key is good for, such as de.*")
	yes := yesFlag(command)
	command.RunE = func(cmd *cobra.Command, args []string) error {
		if !cmd.Flags().Changed("pattern") {
			return usageErrorf("--pattern is required, such as --pattern 'de.*'")
		}
		if err := controlkeys.CheckPattern(pattern); err != nil {
			return err
		}
		key, err := readControlKey(cmd, args[0])
		if err != nil {
			return err
		}
		if !*yes {
			if err := confirm(cmd, args[0] == "-", func() (string, error) {
				list, err := structuredReply[controlkeys.List](cmd, *site, control.Request{Action: "controlkey.list"})
				if err != nil {
					return "", err
				}
				if there, err := list.Find(key.Fingerprint); err == nil {
					return "", controlkeys.AlreadyThere(there)
				}
				return fmt.Sprintf("Fingerprint: %s\nType:        %s, created %s\nUser IDs:    %s\nLet this key sign control messages for %s",
					key.Fingerprint, key.Type, key.Created.Format(time.DateOnly), strings.Join(key.UserIDs, ", "), pattern), nil
			}); err != nil {
				return err
			}
		}
		return runControlCommand(cmd, *site, control.Request{Action: "controlkey.import",
			Args: []string{base64.StdEncoding.EncodeToString(key.Data), pattern}})
	}
	return command
}

// readControlKey reads the key in the file name, or in standard input if name
// is "-".
func readControlKey(cmd *cobra.Command, name string) (pgpcontrol.Key, error) {
	input := cmd.InOrStdin()
	if name == "-" {
		name = "standard input"
	} else {
		file, err := os.Open(name)
		if err != nil {
			return pgpcontrol.Key{}, err
		}
		defer file.Close()
		input = file
	}
	data, err := io.ReadAll(io.LimitReader(input, pgpcontrol.MaxKeyBytes+1))
	if err != nil {
		return pgpcontrol.Key{}, err
	}
	key, err := pgpcontrol.ParseKeyFile(data)
	if err != nil {
		return pgpcontrol.Key{}, fmt.Errorf("%s: %w", name, err)
	}
	return key, nil
}

// findControlKey asks the daemon, read-only, for the key that name means.
func findControlKey(cmd *cobra.Command, site, name string) (controlkeys.Info, error) {
	list, err := structuredReply[controlkeys.List](cmd, site, control.Request{Action: "controlkey.list"})
	if err != nil {
		return controlkeys.Info{}, err
	}
	return list.Find(name)
}

// lookAtControlKey says what an import would add, for the web admin interface,
// which cannot read the file itself. It takes the first two arguments of
// controlkey.import, and changes nothing.
func (s *daemon) lookAtControlKey(args []string) (controlkeys.Offer, error) {
	if len(args) != 2 {
		return controlkeys.Offer{}, errors.New("expected a key and its patterns")
	}
	if err := controlkeys.CheckPattern(args[1]); err != nil {
		return controlkeys.Offer{}, err
	}
	public, err := decodeControlKey(args[0])
	if err != nil {
		return controlkeys.Offer{}, fmt.Errorf("the file is refused: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.controlKeys.Offer(public, args[1])
}

// decodeControlKey reads a key file that came in base64.
func decodeControlKey(text string) (pgpcontrol.Key, error) {
	data, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return pgpcontrol.Key{}, errors.New("the key is not base64")
	}
	return pgpcontrol.ParseKeyFile(data)
}

// controlKeyAction requires the daemon's mutex. It runs the actions that
// change the keys, and says what each did.
func (s *daemon) controlKeyAction(action string, args []string) (string, error) {
	if known, _ := control.ActionOf(action); !known.Fits(args) {
		return "", fmt.Errorf("%s got %d arguments", action, len(args))
	}
	var next controlkeys.Set
	var key controlkeys.Key
	var done string
	var err error
	switch action {
	case "controlkey.defaults":
		return s.installDefaultControlKeys()
	case "controlkey.pattern":
		done = "changed"
		next, key, err = s.controlKeys.SetPattern(s.site, args[0], args[1])
	case "controlkey.enable":
		done = "enabled"
		next, key, err = s.controlKeys.SetEnabled(s.site, args[0], true)
	case "controlkey.disable":
		done = "disabled"
		next, key, err = s.controlKeys.SetEnabled(s.site, args[0], false)
	case "controlkey.remove":
		done = "removed"
		next, key, err = s.controlKeys.Remove(s.site, args[0])
	default:
		return "", fmt.Errorf("unknown control action %q", action)
	}
	return s.useControlKeys(next, key, done, err)
}

// useControlKeys requires the daemon's mutex. It uses the keys that a change of key
// gave, and says what that did. Also after an error, next is what the settings
// file has.
func (s *daemon) useControlKeys(next controlkeys.Set, key controlkeys.Key, done string, err error) (string, error) {
	s.controlKeys = next
	s.renewControlChecks()
	if err != nil {
		return "", err
	}
	return done + " " + key.String() + "\n", nil
}

// importControlKey reads a key before it takes the daemon's mutex, since a large one
// can take seconds.
func (s *daemon) importControlKey(args []string) (string, error) {
	if known, _ := control.ActionOf("controlkey.import"); !known.Fits(args) {
		return "", fmt.Errorf("controlkey.import got %d arguments", len(args))
	}
	public, err := decodeControlKey(args[0])
	if err != nil {
		return "", err
	}
	shown := ""
	if len(args) == 3 {
		if shown = args[2]; shown == "" {
			return "", errors.New("it is not said which key was shown")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next, key, err := s.controlKeys.Import(s.site, public, args[1], shown)
	return s.useControlKeys(next, key, "imported", err)
}

// installDefaultControlKeys requires the daemon's mutex.
func (s *daemon) installDefaultControlKeys() (string, error) {
	next, defaults, err := s.controlKeys.InstallDefaults(s.site)
	if err != nil {
		return "", err
	}
	s.controlKeys = next
	s.renewControlChecks()
	var out strings.Builder
	for _, key := range defaults {
		done := "kept"
		if key.Installed {
			done = "installed"
		}
		fmt.Fprintf(&out, "%s %s\n", done, key)
	}
	return out.String(), nil
}

// refreshControlKeys fetches the published copies of the keys, and joins them with
// those of the site. It holds the daemon's mutex only to read and to save them, so
// nothing waits for the network or for a large key.
func (s *daemon) refreshControlKeys(ctx context.Context) (controlkeys.Refresh, error) {
	if !s.refreshingKeys.TryLock() {
		return controlkeys.Refresh{}, errors.New("the keys are being refreshed already; look again when that has ended")
	}
	defer s.refreshingKeys.Unlock()
	s.mu.Lock()
	from := s.controlKeys
	s.mu.Unlock()
	addresses := from.Addresses()
	var answers []keysource.Answer
	if len(addresses) > 0 { // Without an address, Fetch asks all sources.
		answers = s.keySource().Fetch(ctx, addresses...)
	}
	if err := ctx.Err(); err != nil {
		return controlkeys.Refresh{}, err
	}
	next, refresh := from.Refresh(answers, time.Now())

	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := s.controlKeys.SaveRefreshed(s.site, from, next)
	if err != nil {
		return controlkeys.Refresh{}, err
	}
	control.NameThings(ctx, refresh.Updated())
	control.NoteChange(ctx, "controlkey.refresh", s.controlKeys.PublishedValues(refresh.Updated()), next.PublishedValues(refresh.Updated()))
	s.controlKeys = next
	s.renewControlChecks()
	return refresh, nil
}
