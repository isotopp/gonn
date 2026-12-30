package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"gonn/internal/article"
	"gonn/internal/control"
	"gonn/internal/spamdesk"
	"gonn/internal/spamfilter"
)

const (
	// listedHits is how many hits gonn spam list shows if not told otherwise.
	listedHits = 50
	// maxTestedFile is the size of a file for gonn spam test in bytes. In base64 it
	// fits into a request (control.RequestSize).
	maxTestedFile = 4 << 20
)

func spamListCommand(site *string) *cobra.Command {
	list := withJSONOutput(&cobra.Command{
		Use:   "list",
		Short: "List what the checks and rules of the spam filter found, the latest first",
		Long: `List the hits of the last 30 days, at most 10,000, the latest first. An article
with several hits is there several times. The options leave out all other hits.

ACTION is what the check or rule says, and ARTICLE what became of the article.
The sender and the subject come from the article itself, so they are gone when it
is. Of a flood of the same thing, the list keeps the latest 100, and says how many
came before.`,
		Example: "  gonn spam list --check body --peer upstream",
		Args:    cobra.NoArgs,
	})
	flags := list.Flags()
	flags.String("check", "", "only hits of this check, or of all your rules with the word rule")
	flags.String("rule", "", "only hits of this rule")
	flags.String("peer", "", "only articles of this peer")
	flags.String("account", "", "only posts of this reader account")
	flags.Int("limit", listedHits, "list at most this many; 0 lists all")
	list.RunE = func(cmd *cobra.Command, _ []string) error {
		request := control.Request{Action: "spam.list"}
		flags.Visit(func(flag *pflag.Flag) {
			if slices.Contains([]string{"check", "rule", "peer", "account", "limit"}, flag.Name) {
				request.Args = append(request.Args, flag.Name+"="+flag.Value.String())
			}
		})
		return runStructuredCommand[spamdesk.HitList](cmd, *site, request)
	}
	return list
}

func spamShowCommand(site *string) *cobra.Command {
	var full bool
	show := withJSONOutput(&cobra.Command{
		Use:   "show <message-id>",
		Short: "Show an article, what the spam filter found in it, and what became of it",
		Long: `Show what became of an article, its hits, and the article itself if it is still
here, with its text decoded. A long article is cut unless --full is set. The JSON
form always has all of it, up to 1 MiB of text.`,
		Example: "  gonn spam show '<a1@example.net>'",
		Args:    cobra.ExactArgs(1),
	})
	show.Flags().BoolVar(&full, "full", false, "show the whole article")
	show.RunE = func(cmd *cobra.Command, args []string) error {
		shown, err := structuredReply[spamdesk.ShownArticle](cmd, *site, control.Request{Action: "spam.show", Args: args})
		if err != nil {
			return err
		}
		shown.Full = full
		return printReply(cmd, shown)
	}
	return show
}

func spamTestCommand(site *string) *cobra.Command {
	return withJSONOutput(&cobra.Command{
		Use:   "test <file|message-id>",
		Short: "Say what the spam filter would do with an article now",
		Long: `Say what the spam filter would do with an article if a peer sent it now. Nothing
is counted or changed. The article is in a file, in standard input if the name is
"-", or on the site if a Message-ID in angle brackets is given.

An article that the site has got is in the counts already, so the test counts one
more. The reasons to reject an article, which come before the filter, are not
looked at.`,
		Example: "  gonn spam test article.txt\n  gonn spam test '<a1@example.net>'",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			request := control.Request{Action: "spam.test", Args: []string{"id", args[0]}}
			if !article.ValidMessageID(args[0]) {
				raw, err := readArticleFile(cmd, args[0])
				if err != nil {
					return err
				}
				request.Args = []string{"article", base64.StdEncoding.EncodeToString(raw)}
			}
			return runStructuredCommand[spamdesk.TestResult](cmd, *site, request)
		},
	})
}

// readArticleFile reads an article from a file, or from standard input if name is
// "-". Its lines may end as in any text file.
func readArticleFile(cmd *cobra.Command, name string) ([]byte, error) {
	input := cmd.InOrStdin()
	if name != "-" {
		file, err := os.Open(name)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		input = file
	}
	raw, err := io.ReadAll(io.LimitReader(input, maxTestedFile+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxTestedFile {
		return nil, errors.New("the article is larger than 4 MiB")
	}
	return withLineEnds(raw), nil
}

// withLineEnds returns an article with the line ends that it has in NNTP.
func withLineEnds(raw []byte) []byte {
	raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	return bytes.ReplaceAll(raw, []byte("\n"), []byte("\r\n"))
}

// listSpamHits lists the hits that fit args, each of which is the name of a flag
// and its value.
func (s *daemon) listSpamHits(ctx context.Context, args []string) (spamdesk.HitList, error) {
	limit := listedHits
	var question spamdesk.Question
	names := map[string]*string{"rule": &question.Rule, "peer": &question.Peer, "account": &question.Account}
	for _, arg := range args {
		name, value, _ := strings.Cut(arg, "=")
		switch name {
		case "limit":
			var err error
			if limit, err = strconv.Atoi(value); err != nil || limit < 0 {
				return spamdesk.HitList{}, errors.New("--limit must be 0 or more")
			}
		case "check":
			if err := checkSpamCheck(value); err != nil {
				return spamdesk.HitList{}, err
			}
			question.Check = value
		case "rule", "peer", "account":
			if value == "" {
				return spamdesk.HitList{}, fmt.Errorf("--%s needs a name", name)
			}
			*names[name] = value
		default:
			return spamdesk.HitList{}, fmt.Errorf("list takes no %q", name)
		}
	}
	return s.desk.List(ctx, question, limit)
}

// checkSpamCheck refuses what is neither a check nor the word for all rules.
func checkSpamCheck(name string) error {
	names := spamdesk.Checks()
	if name != string(spamfilter.ByRule) && !slices.Contains(names, name) {
		return fmt.Errorf("%q is not a check; the checks are %s, and rule for your own rules", name, strings.Join(names, ", "))
	}
	return nil
}

// findSpamHits returns a page of the list of hits, with those of a flood in one row.
// args are as in readHitQuestion.
func (s *daemon) findSpamHits(ctx context.Context, args []string) (spamdesk.HitPage, error) {
	question, place, err := readHitQuestion(args)
	if err != nil {
		return spamdesk.HitPage{}, err
	}
	return s.desk.Find(ctx, question, place)
}

// readHitQuestion reads the arguments of spam.find. Each is a name and its value.
func readHitQuestion(args []string) (q spamdesk.Question, place spamdesk.Place, err error) {
	texts := map[string]*string{"check": &q.Check, "rule": &q.Rule, "peer": &q.Peer, "account": &q.Account, "action": &q.Action}
	numbers := map[string]*int64{"until": &q.Until, "next": &place.Next, "open": &place.Open}
	for _, arg := range args {
		name, value, _ := strings.Cut(arg, "=")
		if text, found := texts[name]; found {
			*text = value
		} else if number, found := numbers[name]; found {
			if *number, err = strconv.ParseInt(value, 10, 64); err != nil || *number < 0 {
				return q, place, fmt.Errorf("%s must be 0 or more", name)
			}
		} else {
			return q, place, fmt.Errorf("find takes no %q", name)
		}
	}
	if q.Check != "" {
		if err := checkSpamCheck(q.Check); err != nil {
			return q, place, err
		}
	}
	if q.Action != "" && q.Action != string(spamfilter.Report) && q.Action != string(spamfilter.Drop) {
		return q, place, fmt.Errorf("the action must be report or drop, not %q", q.Action)
	}
	return q, place, nil
}

// shownID returns the only argument. The desk refuses it if it is no Message-ID, so it may
// be empty.
func shownID(args []string) string {
	if len(args) != 1 {
		return ""
	}
	return args[0]
}

// testSpam looks at the article with a Message-ID, or at one in base64.
func (s *daemon) testSpam(ctx context.Context, args []string) (spamdesk.TestResult, error) {
	if len(args) != 2 || args[0] != "id" && args[0] != "article" {
		return spamdesk.TestResult{}, errors.New("expected id or article, and a value")
	}
	if args[0] == "id" {
		return s.desk.TestStored(ctx, args[1])
	}
	raw, err := base64.StdEncoding.DecodeString(args[1])
	if err != nil {
		return spamdesk.TestResult{}, err
	}
	return s.desk.Test(raw)
}
