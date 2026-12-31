# Monitoring: user stories

Status: approved in advance by the operator on 2026-12-30. Planning input: [findings](findings.md) M-01 to M-07, M-09 to M-11 and M-14 to M-16.

## Problem statement

The operator trusts the alerts and the first page of the admin interface to say when something is wrong. For a failed buffer, a disk that hangs, a site out of connections or somebody who guesses passwords they say nothing. When a peer gets no articles, they say so after an hour, but not why. And when the operator asks who changed something, the journal knows neither the old value, nor who logged in, nor what a peer changed itself.

## Out of scope

- Metrics for each peer that sends to us (M-08). They are on the path of every article and stay in the [backlog](../../future-work.md#backlog).
- A Grafana dashboard, traces, a service for logs.
- Sending the audit log somewhere. The log of the system has each entry too.
- The second factor and changes of passwords. The journal gets the kinds of entries that they will need.

## US-01: A fault that loses articles pages me

As an operator, I want an alert and an item on the first page when gonn runs but does not do its work.

- A failed buffer pages, a failed queue makes a ticket, and both name it.
- If no sync round has ended for some minutes, that pages. After 10 s the log names the store that hangs.
- Free space that goes up and down around the limit pages. gonn takes articles again only when there is a margin above the limit.
- A daily expiry that failed makes a ticket.
- The first page shows the same, by the test that compares it with `alerts.yml`.
- A journal that cannot be written counts as a failed store.

Evidence: tests of the rules with promtool where it is installed; a daemon test for each state with the fault hooks.

## US-02: I see why a peer gets nothing

As an operator, I want to know whether the peer hangs, hangs up or refuses, without asking its operator first.

- The first session that fails after one that worked is a warning in the log, with the step and the reason. The first that works again is an information.
- `gonn peer status` and the page of the peer have the last error and its time.
- Failures are counted by peer and step, and articles dropped from a queue by peer and reason. One rule looks at the articles that were lost.

Evidence: a peer that never answers, one that closes, one that defers all.

## US-03: I see who takes up the connections

As an operator, I want to see how full gonn is and whom it turns away, before users tell me.

- Sessions over NNTP by state, their limit, and refused connections by reason; the same for the limits on the web that the security epic adds.
- A failed accept is a warning in the log and is counted.
- Open files and their limit.
- A rule for sessions near the limit and for failed accepts.

Evidence: daemon tests with a small limit of sessions; the label values come from fixed lists.

## US-04: Guessing passwords is seen

As an operator, I want to notice when somebody tries passwords, also from many addresses.

- Logins by service and result: good, failed, locked out, no free place for the check. The number of addresses that are locked out.
- Rules for many failures, and for logins that find no free place for ten minutes.
- No name and no address is in a metric.

## US-05: The journal is an audit log

As an operator, I want to find out afterwards who did what, and what it was before.

- **Logins:** admins and readers in the web, with address; logouts; sessions that an operator ended. Peers in their app: the first use in a day for each login and address.
- **Failed logins,** all services, summed up by hour and address. The name is there only if the account exists.
- **Changes** have the old and the new value. For a secret, only that it changed.
- **Peers** that change their own subscription, and what **gonn does itself**: a control message that took effect, a key that a refresh changed, an expiry that failed.
- **Who used a command,** as far as `sudo` says, marked as "as the command said".
- Limits by kind, and addresses of readers for 30 days, as in the [findings](findings.md#audit-log).
- `gonn admin log` and the page of the journal can show one kind alone. What they show today, they show as before.
- An entry never holds up a login or a reply.

Evidence: a flood of failed logins from many addresses leaves all changes in place, and writes at most once a minute.

## US-06: The numbers say what the handbook says

- The history has the articles that the spam filter dropped.
- The handbook tells articles that were never queued from those that were dropped later.
- Chapters 11, 15 and 20 describe the new numbers, rules and entries.

## US-07: gonn tells about itself without help

As an operator, I want to see a full disk, an old certificate and a gonn that grows without another exporter, and to see how the services for readers and admins do.

- The end of the certificate and the limit for free space are numbers, each with a rule that needs nothing but gonn. The check from outside stays.
- Memory, processor time and goroutines have the usual names. What the system does not tell is absent.
- Reading over NNTP has numbers and times by group of commands. The admin interface and the peers' app and API have requests by app and result.
- Also counted: refused searches, transfers that broke off in both directions, control messages that wait, and the time for mail to moderators. A rule looks at damaged blocks of the header file.
- No name, address or group is in a metric, apart from the names of our peers, as today.

Evidence: a test for each number; the reading load does not get slower.

## Notes

- **Decided by Claude, confirmed by the operator on 2026-12-30:** a journal that cannot be written stops the feed (M-10); what readers change in their subscriptions is not entered; 90 and 30 days; the name of a failed login is stored only if it exists.
- A mistyped setting is written into the journal with its value today, which may be a password. The security epic closes that first.
- The passwords and second factor epic needs T-06 and T-07 of this one.
