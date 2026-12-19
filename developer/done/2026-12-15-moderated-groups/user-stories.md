# Moderated groups and mail

Approved 2026-12-15 (revision 2). Revision 2: submissions are wrapped by default, with plain mail as an option of each moderated group; the default limits, the empty moderators list and the counts in memory are approved. Changed 2026-12-19 by the operator: `gonn init` writes the lines of INN's sample moderators list.

## Problem statement

gonn carries moderated groups but does not support them. A reader cannot post to one: gonn refuses the post, because it cannot forward it to the moderator (RFC 5537 section 3.5 step 7). A moderator cannot post either, since gonn refuses posts with an `Approved` header field too. From peers, gonn accepts articles without `Approved` and shows them to readers, although RFC 5537 section 3.7 step 5 says a serving agent MUST reject them. (The conformance review's finding C30 judged this by the relaying rule of section 3.6, a MAY, and missed the serving rule.)

Once gonn sends mail for its readers, a stolen or careless account can make it send a lot. gonn has no limit on how often an account may post.

Sources: conformance findings C13, C22 and C30 ([review](../2026-12-13-protocol-conformance/conformance-review.md)); RFC 5537 sections 3.5 to 3.9, 4.1, 5.3 and 6; RFC 6048 section 2.4; the operator's decisions of 2026-12-15. [Glossary](../2026-11-29-gonn/GLOSSARY.md).

## Out of scope

- PGP in any form: signing posts, verifying signed articles, and letting verified control messages skip the review. This is a theme of its own in the improvement plan.
- Proof that an article from a peer was really approved. `Approved` is plain text, and RFC 5537 section 6 knows no standard way to check it. An article from a peer that has the field is accepted.
- A tool for moderators: receiving submissions, queues, or approving inside gonn. A moderator reads mail and posts with a newsreader or their own software.
- A mail queue in gonn. The mail server has one; if it does not take the mail, the post is refused.
- Local delivery through a `sendmail` command, mail on port 25, and submission without TLS.
- An email address per reader account.

## US-01 · Unapproved articles from peers are refused

As a reader, I see only approved articles in a moderated group.

- An article from a peer whose `Newsgroups` names a moderated group this site carries, without an `Approved` field, is refused: `437` to `IHAVE`, `439` to `TAKETHIS`, with the reason `no Approved header for moderated group <name>`. This holds for the whole article, also when it is crossposted to unmoderated groups.
- Control messages are treated alike. A cancel to a moderated group needs `Approved` too (RFC 5537 section 5.3).
- An `Approved` field without a mailbox does not count, as RFC 5536 section 3.2.1 requires a mailbox list.
- A refusal counts as a rejected article and is logged with its reason, as other refusals are.
- Articles already stored stay, also when a group becomes moderated later.

**Completion evidence.** Package tests for each kind of article and both commands. The INN harness's row `moderated-unapproved` changes from different to the same.

## US-02 · Moderators post approved articles

As a moderator with a reader account, I can post an article with an `Approved` field to the groups I moderate.

- A reader account has a list of group patterns it moderates, empty by default: `gonn reader moderates <user> <patterns>`, and `--moderates` on `gonn reader add`. `gonn reader list` shows it, also as JSON. It is kept in `readers.yaml` and applies at once, like the account's other settings.
- A post with `Approved` is accepted if the patterns match **every** moderated group in its `Newsgroups`. The text of the field is the moderator's choice; gonn checks only that it is a mailbox list.
- Otherwise the post is refused with `441`, naming the first group the account does not moderate. It is not forwarded: RFC 5537 section 3.9 wants no `Approved` on a forwarded post.
- `Approved` on a post to no moderated group is refused with `441`, since the group may be moderated at other sites.
- The account must still be allowed to post to the groups, and the other rules for posts stay.
- A moderator can post a submission under its original Message-ID, also when it was forwarded by this site (US-04).

**Completion evidence.** Package tests for the matches and refusals, including crossposts to two moderated groups. A daemon test: an account gets the permission, posts, and loses it again without a restart.

## US-03 · The operator sets up mail and the moderators' addresses

As the operator, I can say which mail server gonn submits to and which address each moderated group has, and check both before a reader depends on them.

- Mail settings are in `site.yaml` with the usual variables and flags: `mail.server` (host and port, default port 587; empty turns mail off, the default), `mail.username`, `mail.password-file`, `mail.from` (the site's own address, also the envelope sender), `mail.timeout` (for a whole submission, default 30 s) and `mail.ca-file` (for a private CA, default the system's).
- gonn submits with STARTTLS and then logs in (RFC 6409, RFC 4954). It never sends a password or a message without TLS, and verifies the server's certificate and name. There is no setting to turn this off.
- The password file follows the rules for secret files; gonn never logs the password.
- The moderators list has INN's format, one `<patterns>:<address>` per line, first match wins; `%s` becomes the group's name with dots changed to dashes, `%%` a percent sign (RFC 6048 section 2.4). `gonn moderators set` reads it from standard input, `show` prints it and `clear` removes it. A list with an invalid line is refused, naming the line, and changes nothing.
- `gonn moderators address <group>` prints the address a post to the group would go to.
- `gonn mail check` connects, starts TLS and logs in, sends nothing, and says which step failed. `gonn mail check --to <address>` also sends a test message.
- `gonn init` writes the lines of INN's sample moderators list: a few hierarchies with their own addresses, then `*:%s@moderators.isc.org`. Its comments, and the handbook, warn that the last line sends posts to local moderated groups there too, unless they are listed above it. (Until 2026-12-19 a site had no list at first, and the handbook gave only the line for `*`.)

**Completion evidence.** Package tests against a small SMTP server in the test: no STARTTLS, a wrong certificate, a wrong password and a timeout each fail with nothing sent in the clear. Tests for the list's format with the examples of RFC 6048. A daemon test for the commands.

## US-04 · A reader's post goes to the moderator

As a reader, I can post to a moderated group, and I know at once whether my post was sent to the moderator.

- A post without `Approved` whose `Newsgroups` names a moderated group goes by mail to the moderator of the **leftmost** moderated group (RFC 5537 section 3.5.1). The address comes only from the moderators list.
- The usual checks for posts come first. The post gets a `Message-ID` and a `Date` if it lacks them, and no `Injection-Date`, `Injection-Info` or `Path` entry of this site. So the mail does not carry the reader's IP address.
- The reply waits for the mail server. If it accepts the mail, the answer is `240` with a text saying that the article went to the moderator. In every other case the answer is `441` with the kind of failure, and the reader can post again: mail is off, no address for the group, no connection, refused by the server, or out of time.
- Only the poster's session waits. Other sessions, feeds and `reload` go on, also when the mail server hangs. At most four submissions run at once; a further one waits within the same time limit.
- A forwarded post is not filed, numbered or relayed, also not in unmoderated groups it is crossposted to, and its Message-ID is not remembered. The approved article can so arrive later under the same Message-ID.
- If the connection breaks after the text was sent, gonn cannot know whether the server took the mail, and answers `441`. The moderator may get the post twice. The handbook says so.
- A reader's cancel or `Supersedes` in a moderated group without `Approved` is forwarded in the same way and withdraws nothing here.
- The mail has one of the two forms of RFC 5537 section 3.5.1, an option of each moderated group ([ADR 0001](adr/0001-wrapped-submissions-by-default.md)). The leftmost moderated group's option counts:
  - **Wrapped**, the default: a mail from `mail.from` whose body is the whole post, as `application/news-transmission; usage=moderate`.
  - **Plain**: the post itself as a mail, with the poster's `From` and `Message-ID`, and `mail.from` as the envelope sender. The article text is not changed; if it needs 8-bit transport that the server does not offer, the post is refused.
- The operator sets the form with `--submission wrapped|plain` on `gonn group add --moderated` and `gonn group moderate <name> true`, and in `gonn group apply` with `add <name> moderated:plain [<description>]` and `moderate <name> true plain`. `gonn group list` shows it for moderated groups, also as JSON; `groups.yaml` keeps it. An approved `newgroup` or a `checkgroups` script keeps the form a group has; a group that stops being moderated loses it.
- Each submission is logged with the account ID, the group, the Message-ID and the result, and counted in `gonn stats` and the metrics.

**Completion evidence.** Package tests for both forms, read back to the exact post. A daemon test of the whole way: a reader posts, the test mail server gets the mail, a moderator's account posts the article with `Approved` and the same Message-ID, and readers and a peer get it. Package tests that a hanging mail server does not hold up another post or `reload`, and that a failure leaves no trace in the history.

## US-05 · Newsreaders see how a moderated group works

As a newsreader user, my client can tell that a group is moderated and where posts go.

- A moderated group has status `m` in `LIST ACTIVE`, `LIST COUNTS` and `NEWGROUPS` if gonn can forward posts to it: mail is set up and the moderators list has an address. Otherwise it stays `n` (RFC 3977 section 7.6.3).
- `LIST MODERATORS` answers `215` with the list, without comments, `503` if there is none, and `501` with an argument. `CAPABILITIES` and `HELP` name it.

**Completion evidence.** Package tests for both statuses and each reply code. The INN harness compares status `m` and the `LIST MODERATORS` format.

## US-06 · Posts are limited per account

As the operator, I can limit how much one account posts, and more strictly how much mail it causes.

- Two limits count posts per account in any 60 minutes: `reader.posts-per-hour` for all posts (default 60) and `reader.moderated-posts-per-hour` for posts forwarded to a moderator (default 10). A forwarded post counts for both. `0` means no limit.
- An account can have its own values, higher or lower, for both: `gonn reader limit <user> [--posts <n>] [--moderated-posts <n>]`; `--reset` goes back to the site's. `gonn reader list` shows them.
- The limits belong to the account, not to the session or address. Posts in parallel sessions cannot get past them.
- A post over a limit is refused with `441`, naming the limit and when the next post is possible. No mail is sent.
- Accepted posts count, and each attempt to submit mail counts, also a failed one. A post refused by the other checks does not.
- Changes apply at once. The counts are in memory; a restart starts them again.
- Refusals are counted in the metrics and logged with the account ID, at most once per account per minute.

**Completion evidence.** Package tests with a test clock for both limits, the account's own values and parallel sessions. A daemon test that the 11th moderated post in an hour causes no mail.

## US-07 · The documentation covers moderation

As the operator, I find in the handbook how to set up moderated groups and what goes wrong.

- The handbook explains the way of a post, the setup of mail, the moderators list, accounts for moderators, the limits, and the failures a reader may report. It says that gonn wraps submissions by default, what a moderator needs to read them, and how to switch a group to plain mail. The reader handouts say what `240` means for a moderated group: sent, not yet published.
- The reference covers every new command, setting, reply and metric. "Differences from INN" no longer lists what this epic removes.
- Finding C30 of the conformance review is corrected.

**Completion evidence.** The demo follows the handbook's steps on a fresh site.

## Notes

- **Groups, not addresses, say who moderates.** A moderated group's address is usually a shared one, such as `comp-lang-c@moderators.isc.org`, not the moderator's own, and a group may have several moderators. Comparing addresses would therefore match nobody, so accounts carry group patterns.
- **No new dependency.** Go's `net/smtp` has STARTTLS and `AUTH PLAIN`. It is frozen but maintained. A provider that offers only other login methods would need a library such as `github.com/wneessen/go-mail`.
- **`moderators.isc.org`** is the usual forwarding address in INN's sample files. Whether it still works was not checked; checking means sending mail to it.
- **Order.** US-01, US-02 and US-06 need no mail and are useful alone.
- US-01 changes transit admission and needs the load check before the merge.
