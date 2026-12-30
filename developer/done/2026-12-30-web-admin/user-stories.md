# Web admin, stage 1: foundation and metrics

Status: approved in advance by the operator on 2026-12-30, and changed the same day to the operator's wishes: the normal web port, read-only accounts, a welcome page in two parts, and statistics for peers.

## Problem statement

Only somebody with a shell on the server can look after a gonn site. `gonn stats` prints a hundred lines of totals since the start, and whether they are good, or worse than yesterday, takes experience or a Prometheus server. Nothing records who changed what. A peer who wants to know how its feed does has to ask.

This epic builds the ground for a web interface beside the commands: a safe way in, a journal of all changes, and pages that show how the site does. It changes nothing on the site yet. The [plan](plan.md) has all four stages and what holds for each. The decisions are in [`adr/`](adr/).

## Out of scope

- Every change through the web but logging in and out. The next stages bring them.
- More kinds of access than the two, a second factor, and logins from outside such as OIDC.
- An interface for other programs. They have `--output json`.
- Alerts by mail or push, and a replacement for Prometheus.
- The log of the daemon in the browser. The journal of the system has it.

## US-01: The operator decides who gets in

As an operator, I want to give a person access to the web admin interface, and to take it away at once.

- `gonn admin add`, `rotate`, `enable`, `disable`, `remove` and `list` manage the accounts, like `gonn reader` those of readers. Passwords are read and stored in the same way.
- **An account has full access, unless it is made with `--read-only`.** A read-only one sees the statistics, which are the overview and the metrics, and nothing else. `gonn admin access` changes it from one to the other, at once.
- The interface is at `/admin/` on the normal web port. `web.admin` switches it on, takes effect at once, and is off by default. While it is off, its paths do not exist.
- If it is on without an account, the login page says which command makes one.
- `gonn reload` reads the accounts file after an edit by hand. A broken file changes nothing.

Evidence: a daemon test from the first account to the login, and one in which disabling an account ends an open session; a read-only account that is refused by every other call, also if one asks it directly.

## US-02: The door is narrow

As an operator, I want this interface to be harder to break into than anything else on my site.

- Nothing below `/admin/` but the login page and its files can be had without a login.
- A login of a reader or peer does not work, also with the same name and password.
- Wrong passwords wait, count and lock out as on all other ways in, and are in the log as `service=admin`. The reply and its time do not tell whether a name exists.
- A session ends after one hour without use and after 12 hours in any case. The page that refreshes itself does not count as use. A new password, disabling or removing the account ends it at once.
- The cookie is out of reach for scripts and is never sent over plain HTTP. Requests from another site or another port are refused.
- Without a session, no call says anything about the site.
- The content security policy is that of the other apps. Nothing that the web port serves, such as an attachment in the newsreader, can run as a script there.

Evidence: a test for each point. One test goes through all registered calls without a session, with a reader's session, with a read-only one and from another origin.

## US-03: Every change has an author

As an operator, I want to see who changed what and when, whether by command or in the browser.

- Each action that changes something is in the journal: time, who, what, on which thing, and whether it worked. A command is shown as `command`, a change in the browser with the account.
- **No password is ever in it**, and neither are long inputs, such as the lines of `group apply`: only their number and the first names.
- It keeps the last 10,000 entries, and survives a restart.
- `gonn admin log` shows it, with filters for the account and the thing, and `--output json`. The app has a page for it, for accounts with full access.
- Each entry is a line in the log too, so it is also where an intruder cannot delete it from the browser.
- If the journal cannot be written, the change still happens, and gonn logs that.

Evidence: a test that goes through all control actions and fails if one does not say whether it changes something and which arguments are secret.

## US-04: One look says whether the site is well

As an operator, I want the first page to tell me whether I have to do something.

- **On top: what needs attention**, worst first, each with what it means and a link to the page or handbook chapter that helps. If nothing does, the page says so.
- It covers what the [example alerts](../../../docs/examples/prometheus/alerts.yml) cover, as far as gonn can know it itself, with the same limits: admission stopped, no articles for an hour, most articles rejected, a peer that takes nothing, a long queue, slow syncs, failing moderator mail, no signature checks, a header file that lags. Also: the certificate ends within 14 days, free space is close to `disk.min-free`, control messages wait for review, and unknown groups wait for a decision.
- **Below: the site** with its version, uptime and listeners, the articles of the last day, and each peer with its state and queue.
- A read-only account sees the same page, without links to what it may not see.
- It is fresh within 10 seconds while the page is in front, and asks for nothing when it is not. If gonn stops answering, the page says since when.

Evidence: a test for each item on the list, on both sides of its limit; a look at a healthy site and at one with a stopped peer.

## US-05: Metrics with a past

As an operator without Prometheus, I want to see how today compares with last week.

- Charts for the last hour, day, week and 90 days: articles by decision, bytes, reply times to peers, the writer and the syncs, queue and deliveries of each peer, posts and web readers, searches, and free space.
- A restart leaves a gap at most, never a spike or a negative value.
- Each chart has its unit, says its values under the pointer and by keyboard, and can be shown as a table. No information is in the color alone. It works in light and dark, and on a phone.
- Each chart names the metric behind it, so that you find it in the [reference](../../../docs/reference/metrics.md) and in Prometheus.
- The history costs the feed nothing that can be measured, and never stops it.

Evidence: tests of the samples over a restart, a change of the clock and a removed peer; a page with 90 days of data that opens within a second.

## US-06: The app is a good tool

As an operator, I want to find my way without a manual.

- A menu with the pages, a way to the handbook from each page, and the name of the site always in sight, for people who run more than one.
- Each view has an address of its own, so back, bookmarks and a link to a colleague work.
- Logged out in the middle of something: after the login, the same page is there again.
- After an upgrade of gonn, an open page says that it must be loaded again, instead of doing odd things.
- It works in the current Firefox, Chrome and Safari, on a phone, by keyboard, and with a screen reader.
- The menu has only what the account may see.

Evidence: tests of the logic apart from the page, as in the newsreader; a round through all pages in the three browsers and with VoiceOver, written down in a report.

## US-07: The documentation says it

- A new chapter of the handbook: switch it on, make an account, full or read-only, limit `/admin/` to some addresses in a reverse proxy, read the pages, and what to do after a break-in.
- The chapters on monitoring, security, containers and upgrading have their part. The references for commands, settings, the site directory, JSON output, metrics and log messages are complete, and so are the examples for fail2ban, Apache and Podman.
- The interface has no reference page. The handbook says that programs should use the commands.

## US-08: The welcome page has two parts

As a visitor, I want to see at once what I can use here and what I can read about it.

- On top are the web interfaces that are switched on: the newsreader, the peers' app and the admin interface, each with whom it is for and which login it wants. Below, clearly set apart and with a heading of its own, is the documentation.
- The two parts look different, so that nobody takes a handbook for an app, also on a phone and in the dark. A screen reader finds both by their headings.
- If no interface is on, the page has only the documentation, without an empty part.

Evidence: tests for all combinations of the three switches; screenshots in light, dark and at the width of a phone.

## US-09: Peers see how their feed does

As the administrator of a peer, I want to see the statistics of our feed in the app where I choose my groups, so that I need not ask.

- **What gonn has for each peer, I see for mine:** articles I took, refused and deferred, those waiting for me, open connections, the round trip, and whether the feed is paused. Now, and as charts over the periods of US-05.
- **Where gonn has no numbers for each peer, I see those of the site, and the page says that they are the whole site's.** That is so today for what comes in: articles accepted, refused, rejected and deferred, bytes, and reply times. The operator decided on 2026-12-30 that peers may see them, since they are partners.
- Other peers do not appear, neither by name nor with their numbers.
- A peer with only one direction sees the part for that one, and what the other would be.
- My login for the feed or for the subscription is enough, and shows only my peer.
- The handbook for peers explains each number, and what to do about a long queue or many refusals.

Evidence: two peers with different traffic, each of which sees its own numbers and nothing of the other's; a login of one peer that asks for the other.

## Definition of done

- The criteria hold with the evidence named. `make check` and `make web-test` pass on the merged result, and `make test-race` once at the end. The epic adds at most 5 seconds to `make check`.
- `make load` and `make relay-load` lose at most 5 % against the start of the epic, with the interface and the history on.
- `/security-review` or an equal review of the branch, with its findings resolved, is in `security-review.md`.
- `web/dist` is rebuilt and committed. No new dependency goes into the binary or the pages.
- `demo.md` goes from an empty site to a page that shows a stopped peer. `CHANGELOG.md` has the entry.

## Notes

- **A second factor is worth thinking about,** since the web port is usually open to the internet, and a password is then all that protects the site. One-time codes (TOTP) need no new library, but a way to set them up and to lose them. Until then the handbook recommends a long password of its own, and limiting `/admin/` in the proxy or firewall where that is possible.
- **Lockout by others.** The failure counts are shared, so somebody behind your address can lock it out for 15 minutes. The commands still work.
- **The documentation can move off the welcome page later,** to the page that `/handbooks/` has already, with one link to it. US-08 keeps it on the page, as a part of its own, which makes that a small step.
- **Counts of what each peer sends us** would let US-09 show them in place of the site's, and would help the operator too. They mean work on the path of every article, so they are not in this epic but on the [backlog](../../future-work.md#backlog). The page is made so that they can take the place of the totals.
- "Free space" becomes a metric with this epic. gonn watches it already, but does not report it.
