# Monitoring review: plan

What holds for all four reviews is in the [plan of the refactoring review](../2026-12-30-refactoring-review/plan.md#all-four-reviews).

**Question:** if something is wrong with a site, do the numbers show it, and do they show where? And does the operator find out afterwards who did what? The measures are two methods:

- **RED**, for everything that answers requests: **r**ate, **e**rrors, **d**uration.
- **USE**, for everything that can be full or busy: **u**tilisation, **s**aturation (what waits), **e**rrors.

**Rank:** High: an outage or a loss that nothing shows, or an alert that is wrong. Medium: the operator sees that something is wrong, but not where. Low: a number that is missing, has a bad name, or that nobody needs.

## Where we stand

Read from the [metrics reference](../../../docs/reference/metrics.md) at `f0375395`, before drop-gnupg. The review checks it against the code. "None" means that no series was found there.

**RED, by service:**

| Service | Rate | Errors | Duration |
|---|---|---|---|
| Transit, `IHAVE`, `CHECK`, `TAKETHIS` | yes, for the site; not by peer that sends | by decision and reason | yes, by command |
| Delivery to peers | by peer | by peer | by peer and command |
| Reader over NNTP | none but for posts | posts only | posts only |
| Web newsreader | by call | by call | by call |
| Admin interface, peers' app and API, handbooks | none | none | none |
| Logins, all kinds | none | log only | none |
| Mail to moderators | yes | by step | none |
| Searches, spam filter | yes | yes | yes |

**USE, by resource:**

| Resource | Utilisation | Saturation | Errors |
|---|---|---|---|
| Filing writer | busy time | none found | through the admission state |
| Disk | free bytes, sync time | sync rounds that wait, compaction debt | failed stores |
| Peer queues | articles that wait | the same | not queued |
| Web requests | running, of 64 | refused over the limit | by result |
| NNTP sessions, ingest workers | none | none | none |
| Slots for password checks | none | none | none |
| Memory, goroutines, open files, processor | none from gonn | none | none |

Metrics for each peer that sends to us are in the [backlog](../../future-work.md#backlog) already. The review ranks that with the rest.

## What to look for

1. **Complete the two tables** from the code: every service and every resource with a limit (queues, pools, slots, locks, tables of fixed size). Each empty field is a finding or gets a reason why it may stay empty.
2. **Are the numbers right?** Does an error count once, and in the right place? Does the duration include what the client waits for? Do the buckets fit the times that are measured? Is a series absent where it should be 0?
3. **Labels.** Series for each peer, buffer or rule grow with the site. None may grow with what strangers send, and none may name a reader.
4. **Alerts.** Each rule in [`alerts.yml`](../../../docs/examples/prometheus/alerts.yml) names a symptom that the operator can act on. Which outage has none? The first page of the admin interface uses the same rules (`internal/attention`), and must not differ.
5. **Break it and look.** On a site made for it, on this machine: a full disk, a slow disk, a peer that hangs, a peer that floods, a mail server that is gone, a store that fails, passwords guessed in a row. For each: which number moves, which alert comes, how long it takes, and whether the log says why.
6. **What does it cost?** Metrics on the path of every article need the [load check](../../future-work.md#decisions).
7. **Do they agree?** `/metrics`, `gonn stats`, its JSON, the history, the admin interface and the handbook.

## Audit log

The audit log, asked for by the operator on 2026-12-30, belongs to this epic. **It extends the [journal](../../../docs/handbook/20-admin-interface.md#the-journal), which exists, and is no second one.**

The journal has each change by command or in the browser, also a failed one, with time, who, what, on which thing, and the result. It keeps the last 10,000 entries in `metadata.sqlite`, and each is also a line in the log. It lacks:

- the old and the new value;
- logins and logouts in the web, and failed ones;
- what readers and peers change themselves;
- what gonn does by itself, such as a signed control message that takes effect. Whether that belongs there is a question for the review;
- who used a command. It says `command` for everybody, since all come as the daemon user.

The review checks this list against the code, and answers the open questions of the audit log with a proposal: how long entries stay, how a flood of failed logins is kept from pushing out the changes, what of it is personal data, and who may read it. The gaps become findings like all others, so the operator can pick them one by one.

A login shows in two places, for two purposes: as a number without a name in the metrics, and as an entry with a name in the journal.

## Out of scope

- Traces, and a service that collects logs. gonn stays one program with a log and `/metrics`.
- The Grafana dashboard. It stays in the [backlog](../../future-work.md#backlog) and is easier once the numbers are complete.
- Privacy as a whole. The review says only what the new numbers and entries would add.

## Done when

- Both tables are complete, each field with its series, a finding or a reason.
- Each trial of step 5 has a result.
- The audit log has a proposal for each open question.
- Each proposal for a metric has its name, type, labels, the number of series on a large site, and the question that it answers.
