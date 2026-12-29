# Unknown groups: user stories

Status: approved by the operator on 2026-12-29.

## Problem statement

Peers send articles for groups that the site does not carry. gonn takes the whole article, rejects it, and only a counter rises. So the operator does not learn which groups are missing, and an unsigned `newgroup` for such a group is lost without a trace.

gonn should collect the names of unknown groups in use, propose what to do with each, and carry out what the operator decides.

## Decided with the operator (2026-12-29)

- A hierarchy counts as carried if the site carries at least one group in it.
- A group becomes a proposal after 3 articles from 2 different authors.
- `junk` is on by default, with a buffer of its own of 256 MB.
- **Articles are never moved.** One in `junk` stays there until the buffer wraps, also if its group is created. It is a source for the names of missing groups, and no more.
- For each group the operator decides `create`, `create` with all others like it, `junk` or `later`.
- The epic is built after signed control messages.

## Out of scope

- Showing articles from `junk` in a group that is created later. They would have to be filed again, and would vanish from the group as soon as the small buffer wraps.
- Creating or junking a group without the operator. Anyone can invent a group by posting to it, and anyone can send an unsigned `newgroup`.
- Changing the subscription at an upstream peer. gonn prints the patterns, and the operator sends them.
- Detecting spam.

## US-01: Articles for unknown groups go to `junk`

As an operator, I want to look at articles for groups that I do not carry, so that I can judge the groups.

- An article whose groups are all unknown is accepted into `junk` instead of rejected, if the junk list (US-04) does not match all of them. All other checks of an article apply first.
- An article that also names a carried group is filed there as today. Its unknown groups are not of interest.
- `junk` is a group that gonn has by itself, like the control groups, with a metabuf and a buffer of its own. It can never push out articles of carried groups.
- Articles in `junk` are not relayed. No reader can post there. A reader sees `junk` only if the pattern of the account names it: `*` does not.
- A cancel that would be honoured for an ordinary article also removes one from `junk`.
- `gonn init` sets it up with a buffer of 256 MiB. An existing site gets it with one command, which says how much space it takes. `junk` can be switched off; then gonn rejects as today, and all other stories still work.

Evidence: session tests for `IHAVE` and `TAKETHIS`; a test that a full `junk` buffer leaves the others alone; a test for each way in which a reader could see it.

## US-02: The operator sees which groups are missing

As an operator, I want a list of the unknown groups, with what I need to decide.

- For each group the list has: how many articles and different authors, when the first and the last came, from which peers, how many had an `Approved` header, the subject and Message-ID of a recent one, and the proposal of US-03 with its reason.
- An unsigned `newgroup` for a group that is not carried goes on the review list of control messages, and the group is a proposal at once, with the description and moderation that the message gives. Such messages cannot push better ones off that list.
- Otherwise only groups with at least 3 articles from 2 authors are proposals. `--all` shows the others too.
- An article counts once, however many peers offer it.
- The table has a fixed limit, since spam can invent any number of names. When it is full, groups that are no proposals go first, those with the fewest articles and quiet for longest before others. Groups without articles for 90 days go too.
- gonn keeps no names or addresses of authors for this, only what it needs to count them.
- The command has `--output json`. `gonn stats` and the metrics have the number of proposals, and not the names of groups.

Evidence: tests for the limit, with 100,000 invented names; a test that the list survives a restart.

## US-03: gonn proposes, the operator decides

As an operator, I want to go through the list and decide on each group with one answer.

| Decision | What happens |
|---|---|
| **create** | The group is created, moderated if a `newgroup` says so. A `newgroup` that waits for it is resolved with it. New articles arrive from then on. |
| **create all like it** | The same for this group and all other proposals in its hierarchy, and for each `newgroup` that waits for a group there. All these are resolved. gonn shows the names and asks once. |
| **junk** | The group goes on the junk list (US-04). It is not created and not shown again. A `newgroup` that waits for it is dismissed. |
| **later** | Nothing changes. The group stays on the list and comes up the next time. |

- One command goes through the proposals on a terminal and asks for each, with the proposal as the default answer. Each decision also has a command of its own for scripts, which takes several groups.
- The default answer is, by the first row that fits:

| The group | Default | Reason |
|---|---|---|
| is in a hierarchy whose signing key is on, such as `de.*` or the Big 8 | junk, this group only | The signed list says which groups exist. An unsigned `newgroup` there is likely forged. |
| has a `newgroup` that waits | create | |
| is in a hierarchy that the site carries | create | |
| is in a hierarchy that the site does not carry | junk, the whole hierarchy | |

- The hierarchy is the first part of the name. For one with a key, the pattern of the key decides.
- "All like it" takes only proposals, not every name that was seen once. In a hierarchy with a key that is on, it is not offered.
- If all articles of a group have `Approved` and no `newgroup` says more, gonn says that the group may be moderated, and asks.
- gonn says when a name differs from a carried group only in case or in one letter, since that is likely an error. The default is junk then.
- If the group comes in another way, by `gonn group add` or a control message, it leaves the list by itself.

Evidence: a test for each decision, with and without a waiting `newgroup`; a test for each row of the defaults.

## US-04: The junk list

As an operator, I want a decision against a group to last until I take it back.

- The junk list has group patterns, such as `alt.example` or `alt.binaries.*`. gonn keeps it in a file of the site.
- An article whose unknown groups all match is rejected as today: it is not kept in `junk`, not counted, and not proposed.
- An unsigned `newgroup` for a group that matches is rejected too.
- The list never affects a carried group. A genuine `newgroup`, or `gonn group add`, creates a group in spite of it.
- Commands add a pattern, show the list and release a pattern. A group that is released can become a proposal again, with articles that arrive from then on.
- Adding a pattern takes the matching groups off the list of proposals. Their articles in `junk` go when the buffer wraps.
- gonn prints the junk list as exclusions for the subscription at an upstream peer, because only that saves the transfer.

Evidence: tests with patterns that match some or all of an article's groups; a test that a released group comes back.

## US-05: The documentation says it

- Chapter 7 explains the way from the list to the decision, and that the first articles of a group stay in `junk`. Chapter 6 has the buffer, chapter 9 what the junk list does not save, chapter 15 what is kept about authors and that `junk` holds whatever strangers send, chapters 11, 16 and 17 the rest.
- The references for the CLI, metrics, settings, site directory and NNTP replies are complete.

## Definition of done

The criteria hold with the evidence named; `make check` passes on the merged result; `make load` and `make relay-load` show no loss; `demo.md` shows an unknown group from the first article to each of the four decisions; `CHANGELOG.md` has the entry.

## Notes

- **Peers see a difference:** they get `235` or `239` for an article that goes to `junk`, where they got `437` or `439`. The counters of articles have a state of their own for it, so that `accepted` keeps its meaning.
- An article in `junk` is in history, so peers do not send it again when its group is created. That is the same as today with a rejected one.
- `junk` holds what strangers send to any group that the junk list does not cover, spam included, until the buffer wraps.
- One command for existing sites, instead of a buffer that appears at the upgrade, because it takes 256 MiB of the disk at once.
