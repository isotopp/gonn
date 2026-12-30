# Web admin, stage 2: daily work

Status: approved in advance by the operator on 2026-12-30.

## Problem statement

The jobs that come up every week need a shell: decide on control messages and unknown groups, give a reader an account, pause a peer, change what a peer gets. Some of them are lists of decisions, for which a terminal is a poor place. `gonn group control list` shows one line for each message, and a `checkgroups` ends in a script to edit and run.

This epic puts these jobs on the web admin interface of [stage 1](../2026-12-30-web-admin/user-stories.md). The [plan](../2026-12-30-web-admin/plan.md) has what holds for all stages, and [what the web does not offer](../2026-12-30-web-admin/adr/0003-what-only-the-commands-can-do.md).

## Out of scope

- The keys of control messages, moderator addresses, storage and settings: [stage 4](../2026-12-30-web-admin-upkeep/user-stories.md).
- New decisions that gonn makes by itself.
- Undo. The journal says what was changed, and most changes have an opposite.
- Registration of readers, and mail to them.
- Withdrawing a reader's post as the operator.

## US-01: Approve control messages

As an operator, I want to go through the pending control messages and decide on each with the facts in view.

- The list has what `gonn group control list` has: the message, its groups, sender, date and what is known of the signature. A good signature, none, and one that cannot be checked look different, and not by color alone.
- One message shows its whole text, why it waits, and what approving it would change here.
- I approve or ignore one message, or several that I selected. With several, each is decided by itself, and the result says for each what happened.
- If something changed since the page was loaded, gonn does not act on the old view, and shows the new one.

Evidence: from a `newgroup` that a peer sends to the group in the catalogue, in a browser; one that another operator decided in between.

## US-02: Bring a hierarchy in line

As an operator, I want to take over a `checkgroups` without editing a script.

- A pending `checkgroups` shows its changes in four parts: groups to add, to remove, to change in moderation, and to describe. Each has a box, and all are ticked but the removals.
- Applying makes the ticked changes in one step, all or none, and then records the serial as applied, as the script does. If something is left out, the page says so before, and what recording the serial then means.
- 10,000 changes stay usable.

Evidence: a test that the page and the script give the same catalogue from the same message; a partial one; a catalogue that changed in between.

## US-03: Decide on unknown groups

As an operator, I want to go through the proposed groups as quickly as in `gonn group unknown review`.

- Each proposal shows the articles, authors and peers that name it, the default decision and its reason.
- I can create it, create all like it, put it or its hierarchy on the junk list, or leave it. One key takes the default and goes on to the next.
- Before a decision for a whole hierarchy, the page names all groups that it covers. gonn decides on those and no others.
- The junk list can be seen and changed, and copied as exclusions for a subscription.
- If articles for unknown groups are not kept, the page says so, and how to switch that on.

Evidence: the cases of the review command, each through the web; a proposal that came between the question and the answer.

## US-04: Manage groups

As an operator, I want to find a group and change it.

- A list with name, moderation and description, with a filter that stays quick with 50,000 groups.
- Add, describe, change the moderation and the submission form, and remove, with the words of the command about what removing does.
- A group's page says where its articles are stored, who its moderator address is, and which peers get it.
- **A change never overwrites edits by hand that are not loaded.** gonn refuses and says to run `gonn reload` first. This holds for the commands too.

Evidence: tests for each change; a file edited by hand; the list with 50,000 groups on a phone.

## US-05: Manage readers

As an operator, I want to give people accounts and help those who cannot get in.

- The list has name, state, groups, what the account moderates, and its limits.
- Add an account, set another password, change groups, moderated groups and limits, disable, enable and remove. A field for group patterns says how many groups it gives while I type.
- The page can make up a strong password and shows it once, to pass on. gonn never shows a stored one.
- Removing says what is lost, as the command does.

Evidence: from a new account to the first login of the reader; a disabled account whose session ends.

## US-06: Manage peers

As an operator, I want to see how each feed does, and to set up, pause and end one.

- The list has the directions, their state, queue and connections, and marks legacy peers. A peer's page adds its Path identities, logins, subscription and charts.
- Set up and change a feed in and out, also a legacy one, whose page says what it costs. Pause, resume, empty the queue, remove.
- **Changing where a feed goes asks for its password again.** Stored passwords are never shown.
- The subscription shows limit, request and result, with the number of groups while I type. The logins of the peer's staff can be added, changed and removed.
- What cannot be undone names the peer and what is lost, such as the waiting articles, and wants its name typed.

Evidence: a feed between two daemons, set up, paused and removed in the browser; a new address without the password, which is refused.

## US-07: The documentation says it

- The chapters on groups, peers, subscriptions, readers and maintenance show the way in the browser beside the command, briefly.
- The chapter on the web admin interface has the weekly round: what waits, what to look at, how to decide.
- The references for commands and JSON output have what was added to them.

## Definition of done

- The criteria hold with the evidence named. `make check` and `make web-test` pass on the merged result. The epic adds at most 5 seconds to `make check`.
- Every page works by keyboard and on a phone.
- `demo.md` takes a control message, an unknown group, a reader and a peer through the browser. `CHANGELOG.md` has the entry.

## Notes

- **A web review stood under "When the need arises" in [future work](../../future-work.md)**, to see first how many unsigned messages are left. The operator asked for it on 2026-12-30.
- Refusing to overwrite edits that are not loaded was on that list too. With two ways to change groups it matters more.
- Bulk creation of readers stays a shell loop.
