# A handbook for peers

Approved by the operator on 2026-12-17, with the seven proposals at the end.

## Problem statement

The peers' app at `/peers/` is for administrators of other sites. They do not run this gonn, and perhaps no gonn at all. Their only guide is a [handout](../../../docs/handouts/peers/feed-subscription.md) that the operator fills in and sends. It mixes three things: the values of one site, how the app works, and the interface for scripts. Who loses the mail has no guide, and a corrected handout does not reach those who have the old one.

The interface itself, `/peers/api/v1/`, keeps its promises to the authors of clients ([ADR 0001](../2026-12-17-web-versions-and-handbooks/adr/0001-versions-of-interfaces-and-apps.md)), so it is worth writing a script or a command-line program for it. What exists is a [reference](../../../docs/reference/management-api.md) that lists every field and status, and two `curl` calls. Neither says how to do a whole task well: how to add one group without losing the others, what to do when somebody else saved first, or how to run it from cron without locking the own address out.

This epic adds a handbook for peers at `/handbooks/peer/`, beside the operators' handbook, and leaves in the handout what only the operator knows. The handbook has two parts:

| Part | Source | For |
|---|---|---|
| The app | `docs/peer/` | Everybody who looks after a feed |
| The client guide | `docs/peer/client/` | Those who write scripts and programs for the peers' interface: typical tasks, with `curl` and Python to copy, and one example program |

The [handbook for readers](../2026-12-17-reader-handbook/user-stories.md) is an epic of its own and needs US-01 of this one.

### Decided by the operator on 2026-12-17

- The client guide covers the peers' interface only, and is a part of the handbook for peers.

### The interface in short

Two calls on one address, `GET` and `PUT` of `/peers/api/v1/{peer}/subscription`, with HTTP Basic. `PUT` replaces the whole request and needs the `ETag` of the last `GET` in `If-Match`. The client guide follows from that.

## Out of scope

- The readers' interface, `/readers/api/v1/`.
- How an operator sets up a peering. That stays in chapters [8](../../../docs/handbook/08-peers.md) and [9](../../../docs/handbook/09-subscriptions.md).
- Changes to the app, except the link in US-04 and the messages in US-10. Its use on phones and with screen readers is an item of its own in [future work](../../future-work.md#accessible-pages-that-work-on-phones).
- Any change to `/peers/api/v1/`. A task that is awkward with today's calls is written down as a proposal, and not built.
- A supported client: the program is an example to copy, without a package, releases or promises of its own.
- Languages other than shell and Python, and the `gonn` command with its `--output json`, which needs access to the site itself.
- Values of one site in a handbook page. The pages are the same on every site and show nothing of it.

## Definition of done

- Each criterion holds on the pages of a running daemon, and the evidence it names is in the epic.
- Every statement about the app or the server was compared with the code or tried.
- Each example was run as it is printed, against a daemon, with a self-signed and with a trusted certificate. Examples use reserved names such as `news.example.net`, keep the password out of the command line, the shell's history and the source, and always verify the certificate.
- The reference stays the only list of fields and status codes. The client guide links to it.
- `make check` passes on the merged result, and `make web-test` if the app changed, with `web/dist` rebuilt and committed.
- `docs/README.md` and the pages that lead to the new ones change in the same commit.

## US-01 · Handbooks side by side

As the operator, I have each handbook in a directory of its own below `docs/`, for its own readers.

- The source of the peers' handbook is `docs/peer/`, and its pages are below `/handbooks/peer/`.
- A page is in one handbook only: nothing of `docs/peer/` is below `/handbooks/operator/`. The addresses of the operators' pages stay.
- `/` and `/handbooks/` list both, each with a sentence that says whom it is for. The sentence of the operators' handbook no longer names those who exchange news with the site.
- Links between the handbooks work on GitHub and on the web.
- `make check` fails for a file in `docs/` that no handbook has, and for one that two have. The checks of links and for secrets cover the new handbook.
- A further handbook then needs its directory, one line that embeds it, and one entry in `Published`. `docs/README.md` says so.

**Completion evidence.** Tests that a forgotten file and one in two handbooks are found. The existing test that follows every link passes with both handbooks.

## US-02 · Choose my groups in the app

As a peer's administrator, I can look at my feed and change it, although I have never seen gonn.

- The handbook begins with what the app does, what I need from the operator (address, peer name, login), and which two kinds of login work.
- It explains the limit, the request and the effective subscription with one example that runs through all pages.
- It explains the patterns, with the rule for which one wins, and examples for common wishes: one hierarchy, a hierarchy without its binaries, one group out of an excluded hierarchy, nothing.
- It goes through a visit step by step: sign in, read the page, change the request, save, check the result, sign out. Names of fields and buttons are those of the app.
- It says what a change does not do: articles that arrived before are neither sent later nor taken back.
- It says why groups come that the list does not show (crossposts), and why a group I asked for does not come (limit, not carried, no new articles).

**Completion evidence.** Every step done in a browser against a daemon, with the pages open beside it. Somebody who does not know gonn changes a subscription with these pages alone, or this is marked as awaiting the operator.

## US-03 · Know what to do when it does not work

As a peer's administrator, I can tell whether I can solve a problem or must write to the operator.

- Every message the app can show is listed with its cause and what to do: rejected login, login of another peer, invalid pattern, changed while editing, server busy, not reachable, login no longer active.
- The message about a subscription that "changed while you were editing" is explained with all its causes: a colleague, the operator's limit, and a change of the groups the site carries. The page says how to keep the draft before reloading.
- Failed logins lead to waits and to a lockout of the address. The page says so, and that scripts and newsreaders at the same address are affected.
- It says what belongs to the operator: the limit, a pause, the password, and the end of the peering.

**Completion evidence.** The list is compared with the messages in `web/peers/src/` and `internal/management`. Each message that can be provoked on a test site was seen.

## US-04 · Find the handbook where I need it

As a peer's administrator, I reach the handbook from the app and from the operator's mail.

- The app has a "Help" link to `/handbooks/peer/`, before and after signing in. It opens in a new tab, so that a draft is not lost.
- The handout has the values of the site (addresses, peer name, username, contact), three sentences on what they are for, and links to both parts of the handbook. What the handbook explains is gone from it.
- The reference of the management API keeps its facts and leads to the client guide for the tasks. Its two example calls move there.
- Chapter 9, `docs/README.md` and the other handouts for peers lead to the handbook where they explained the same.
- Chapter 15 and the [example for Apache](../../../docs/examples/proxy/apache.conf), where they say how to refuse `/handbooks/` at a proxy, say that the help link of the app and the handout need `/handbooks/peer/`.

**Completion evidence.** A search finds no explanation of the app or of patterns that is in two places, except the operators' own [section on patterns](../../../docs/handbook/07-groups.md#group-patterns). A search for `curl` finds calls of the peers' interface only in the client guide. The link is tried with a half-written draft.

## US-05 · First answer in a few minutes

As the author of a client, I get from a login to a first answer, and know that the interface stays.

- The first page says what can be done with the interface and what cannot: read the own subscription and change the own request; not the limit, other peers, or the state of the feed.
- It shows how to keep the login in a file that only I can read, for `curl` and for Python, and how to trust a self-signed certificate. `-k` and its like appear only as what not to do.
- The first call is there with `curl` and with Python, with its answer.
- It says what `v1` promises and what a client owes in return: ignore unknown fields, send no unknown ones, and take the address with its version as fixed.

**Completion evidence.** The page followed from an empty directory on macOS and on Linux.

## US-06 · Change the request safely

As the author of a client, I change the request without undoing what somebody else did.

| Task | `curl` | Python |
|---|---|---|
| Show the limit, the request and the groups that result | yes | yes |
| Replace the request | yes | yes |
| Add or remove a pattern and keep the others | | yes |
| Try again after `412` | explained | yes |
| End the feed for now, and take it up again with the same request | yes | yes |

- Read, change and write with `If-Match` are explained once, with what goes wrong without them.
- After `412` the client reads again and applies its **change** to the new request, instead of sending its old text. It gives up after a few attempts.
- `412` can also come when nobody edited: a change of the site's groups gives a new `ETag`.
- If the answer to a `PUT` is lost, the client reads again and compares before it repeats.
- After saving, the client compares what it asked for with `effectiveGroups` and says which patterns select nothing.

**Completion evidence.** A run with two clients that save at the same time: both changes are in the result. A run with an answer that is cut off.

## US-07 · Run it unattended

As a news administrator, I let a timer keep my feed right.

- **Request from a file.** A file under version control holds the request. The client saves only if it differs, so that it can run as often as I like.
- **Request from my own groups.** The list of the groups my site carries becomes a request, shown for gonn and for INN. The page says how to shorten it to patterns and that a body has at most 64 KiB.
- **Tell me what changed.** The client compares limit and groups with the last run, and reports only a difference, such as a wider limit or a group that is gone.
- **Several upstreams.** One configuration, one run, and a failure at one does not stop the others.
- Exit codes tell apart: nothing to do, changed, wrong login, not reachable. A cron line and a systemd timer use them.
- The page recommends how often to ask, because each request costs the server a password check.

**Completion evidence.** Each task run twice in a row against a daemon, where the second run changes nothing. The list of an INN `active` file tried with a file made up for it.

## US-08 · Do the right thing after an error

As the author of a client, I know for each error whether to stop, wait or try again.

- A table groups the status codes by what a client does: correct the request (`400`, `413`, `415`, `428`), stop and tell a person (`401`, `403`, `404`), read again (`412`), wait (`429`, `503`), try later (`500`, no connection). Causes stay in the reference.
- **A client never repeats a `401` by itself.** Repeated failures slow down all logins from the address and then lock it out, the news feed included if it logs in from there.
- `Retry-After` is obeyed, with a limit on attempts.
- The text of an error is shown to people. Programs decide by the status alone.
- Timeouts: a login may wait 20 seconds for a free slot (`web.login-wait`), and after failed logins up to 30 seconds before that (`GONN_LOGIN_MAX_DELAY`). The examples allow for both defaults together.

**Completion evidence.** `400`, `401`, `403`, `412`, `429` and `503` provoked on a test site, with what the example program did.

## US-09 · A program to start from

As the author of a client, I can copy a working program and change it.

- `docs/peer/examples/` has one Python file that does the tasks of US-06 to US-08 as commands, such as `show`, `set`, `add`, `remove`, `apply` and `watch`.
- It needs nothing but Python 3 and its standard library, and can be read from top to bottom in a few minutes.
- The guide quotes its functions, and a check finds a quotation that differs from the file.
- It can be downloaded from the running site as plain text, like the other examples.

**Completion evidence.** One daemon test runs the program through a whole round: show, add, a conflict, apply twice, a wrong password. It takes about a second beside the other daemon tests.

## US-10 · The app says what is wrong

As a peer's administrator, I get a message that tells me what to do, also when I am locked out or the server is slow.

- A locked-out address (`429`) is told so, and how long to wait at most, from `Retry-After`.
- The app waits longer than the server may let a login wait with its default settings: 20 seconds for a free slot, after a delay of up to 30 seconds. While it waits, it says so.
- The interface does not change.

**Completion evidence.** Tests in `web/peers/src/`. The lockout is seen in a browser.

## Questions answered

The proposals below were approved with the stories.

1. **Screenshots?** *Proposal: no.* The server sends only SVG as pictures, so it would need a change, and pictures grow old unnoticed. The app has one page, and words with the exact names of its fields are enough.
2. **The help link in the app (US-04)?** *Proposal: yes.* It changes nothing else in the app.
3. **Does the handbook also explain the feed itself**, such as offering articles to this site, refusals and response codes? *Proposal: no, one page of links.* The [NNTP responses](../../../docs/reference/nntp-responses.md) and the [peering request](../../../docs/handouts/peers/peering-request.md) have it, and the app does not touch it.
4. **Correct two messages of the app on the way?** Reading its code for this plan showed two cases where the app says something unhelpful, and the handbook would have to explain that away. A locked-out address (`429`) gets only "The server could not process the subscription." And the app gives up after 12 seconds (`web/peers/src/subscription.ts`), while the server may let a login wait 20 seconds for a free slot, and longer after failed logins. The app then says that it could not reach the service. *Proposal: yes, as a small story of its own in this epic* (US-10). Neither changes the interface.
5. **Python with or without `requests`?** *Proposal: the standard library only*, as the program in the [handout for moderators](../../../docs/handouts/moderators/approving.md) does. Nothing has to be installed, at the price of a few more lines.
6. **A test for the example program in `make check`?** *Proposal: yes, one, skipped where `python3` is missing.* GitHub's Linux machines have it. The interface itself is guarded already, but the program has logic of its own, such as the conflict in US-06. The single calls on the pages are run by hand, once.
7. **`jq` in the shell examples?** *Proposal: no.* `curl` covers the tasks that need no JSON read by the shell, and Python the others. That is why the table in US-06 has gaps.

## Notes

- **Names.** `/handbooks/operator/` and the reserved `/handbooks/reader/` are singular, so this is `/handbooks/peer/`, although the app is at `/peers/`.
- **US-01 comes first**, also for the handbook for readers. Today `docs/` as a whole is the operators' handbook. Without the split, every new directory would appear there as well.
- **`make check` is enough.** Nothing here touches the ingest path, so no load check is needed.
- **After US-01, the app (US-02, US-03) and the client guide (US-05 to US-09) can be written side by side.** US-04 ends the epic, since it removes what both parts replace.
- **No versions change.** The guide only uses `v1`. If the work shows that a fact in the reference is wrong, the reference is corrected, and the code only with approval.
- **No `304`.** `GET` does not look at `If-None-Match`, so `watch` gets the full answer each time. Adding it might count as additive or not under the ADR; nothing here needs it.
