# JSON output

The fields that commands print with `--output json`. The [command reference](cli.md) has the commands.

With `--output json`, the commands on this page print one JSON document, indented, on standard output. The daemon sends the same data for both forms and `gonn` prints the text or the JSON from it, so the two cannot disagree. Field names are in snake case. Counts and sizes are numbers (sizes in bytes), durations are numbers of seconds, and points in time are RFC 3339 strings. A value that could not be read is `null`, with the error in a string field of the same name ending in `_error`; that field is left out when there is no error. A `gonn` facing a daemon started from an older binary fails with exit 1 and `the running site sent no data for <command>; it runs an older gonn than this one, so restart it with this binary`.

## `gonn peer list`

```json
{
  "peers": [
    {
      "name": "both",
      "legacy": false,
      "inbound": { "username": "both-in", "paused": true, "has_password": true },
      "outbound": {
        "address": "news.example.net:563", "username": "both-out", "paused": false, "connections": 4,
        "has_password": true, "tls_mode": "implicit", "tls_name": "feed.example.net", "queue_window_seconds": 604800
      },
      "path_identities": ["news.example.net", "old.example.net"],
      "spam_report_only": false,
      "subscription": {
        "allowed": "*", "requested": "comp.*",
        "effective": { "allowed": "*", "requested": "comp.*" }
      },
      "management_users": ["both-staff"]
    },
    {
      "name": "inn",
      "legacy": true,
      "inbound": { "from": ["news.example.org", "192.0.2.0/28"], "paused": false, "has_password": false },
      "outbound": {
        "address": "news.example.org:119", "paused": false, "connections": 4,
        "has_password": false, "queue_window_seconds": 604800
      },
      "path_identities": ["inn"],
      "spam_report_only": true,
      "subscription": { "allowed": "", "requested": "", "effective": { "allowed": "", "requested": "" } },
      "management_users": []
    }
  ]
}
```

`peers` is sorted by name; a direction without an agreement is `null`. No password or verifier appears.

| Field | Meaning |
|---|---|
| `legacy` | `true` for a peer whose feeds run without TLS and login. Its directions have no `username` and no `tls_` fields. |
| `inbound.from` | The host names, addresses and networks that a legacy peer connects from. |
| `paused`, `has_password` | Whether the direction is paused, and whether a password is set for its login. |
| `outbound.connections` | The largest number of connections to open to the peer, the default included. |
| `outbound.tls_mode`, `tls_name`, `tls_ca` | As set with `gonn peer outbound set`; the mode is `implicit` or `starttls`. The name and the CA file are left out if they are not set. |
| `outbound.queue_window_seconds` | How long an article waits for the peer at most, the default included. |
| `path_identities` | The names gonn looks for in `Path` before it queues an article for the peer: those set with `--path-identity`, or else the peer's name. |
| `spam_report_only` | Whether the [spam filter](nntp-responses.md#the-spam-filter) only reports what it finds in the peer's articles, as set with `gonn peer spam`. |
| `subscription` | The patterns that you allow the peer and that it requests, as in `gonn peer subscription show`. `effective` has those in use. |
| `management_users` | The names of the peer's management logins, sorted. |

## `gonn peer status`

`gonn peer status <peer> --output json` is one peer's entry of that list, plus its outbound work:

| Field | Meaning |
|---|---|
| `name`, `legacy`, `inbound`, `outbound`, `path_identities`, `spam_report_only`, `subscription`, `management_users` | As in `peer list`. |
| `outbound_queue_waiting` | Articles waiting in the peer's queue. |
| `outbound_in_flight` | Articles being transferred to the peer now. |
| `outbound_open_connections` | Connections open to the peer now. `outbound.connections` is the most there may be. |
| `outbound_last_failure` | The latest connection to the peer that failed since gonn started: `at`, the `step` ([connect, login and so on](metrics.md#failed-connections-to-a-peer)), `error`, and `over`, whether the peer has answered offers since. Missing if none failed. |

## `gonn stats`

`gonn stats --output json` holds the same values as the text form ([metrics reference](metrics.md#gonn-stats)), in this shape. A *latency* is `{"count": <observations>, "p50_seconds": <number or null>, "p99_seconds": <number or null>}`, with `null` while nothing was observed; *by command* is an object with one latency each for `ihave`, `check` and `takethis`.

| Field | Meaning |
|---|---|
| `listeners` | `nntp_implicit_tls`, `nntp_starttls`, `management_https`, `metrics_http`: each listener's address, `""` when it is not configured. |
| `started`, `uptime_seconds` | When the daemon started, and for how many whole seconds it has run. |
| `admission` | `state` (`running`, `disk_full`, `low_space`, `failed`), `reason` (`""` while running), and `failed`: a list of `{"store", "error"}`. |
| `storage_free_bytes` | The bytes that can still be written on the filesystem of the storage directory, or `null` with `storage_free_bytes_error`. |
| `storage_min_free_bytes` | [`disk.min-free`](environment.md#free-space) in bytes, or 0 if it is off. |
| `certificate_ends` | When the first certificate of the chain in use ends, in UTC. |
| `expiry_runs` | `ok`, `failed`: the runs of the daily [expiry](../handbook/12-maintenance.md#expiry). `failing`: whether one failed and no run has ended well since, also none by hand. |
| `nntp_connections` | `sessions`: the open sessions by state, `login`, `reader` and `peer`. `sessions_limit`: how many there may be in all. `refused`: the connections turned away, by [reason](metrics.md#refused-connections). |
| `web_connections` | A list of `{"service", "open", "limit", "refused"}`, for the web listener (`management`) and the plain metrics listener (`metrics`). `limit` is 0 if there is none. `refused` counts by [reason](metrics.md#refused-connections): `full`, `address`, `accept_failed`. |
| `logins` | A list of `{"service", "ok", "failed", "locked_out", "busy"}`: the [logins](metrics.md#logins) by service and result. |
| `login_addresses_locked` | How many addresses are [locked out](../handbook/15-security.md#failed-logins-and-the-lockout) now. |
| `articles` | `accepted`, `accepted_bytes`, `refused`, `rejected`, `deferred`, `junk`: the articles for [unknown groups](nntp-responses.md#articles-for-unknown-groups) that were kept, `spam`: those that [the spam filter](nntp-responses.md#the-spam-filter) dropped, `spam_reported`: those with a hit that it did not drop, and `spam_filter_failures`: those that went past it because it failed. |
| `spam_filter` | `check`: the latency of [the spam filter](nntp-responses.md#the-spam-filter) for each article, and `keys`: a list of `{"check", "keys", "dropped"}`, the [keys](metrics.md#prometheus-series) in the table of each check that counts articles, and those that lost their place in it. |
| `offers_deferred` | `in_transfer`, `admission_stopped`, `store_error`: [offers of peers put off](metrics.md#deferred-offers), by reason. |
| `transit_replies` | By command: the transit reply times. |
| `reader_posts` | Latency of reader posts. |
| `posts_over_limit` | `posts`, `moderated`: reader posts refused by each [post limit](site-yaml.md#post-limits). |
| `posts_forwarded` | Reader posts [mailed to a moderator](nntp-responses.md#posts-to-moderated-groups). |
| `posts_forward_failed` | Those that could not be mailed, by the step that failed: `prepare`, `wait`, `connect`, `tls`, `login`, `sender`, `recipient`, `message`. |
| `control_checks` | The [check of control messages](metrics.md#control-messages): `ready`, `reason` why not (`""` if ready), `messages`, the number checked for each state, and `applied` and `older`, the [genuine messages](cli.md#genuine-messages) that took effect, and those that did not because a newer one had (a `checkgroups` with an [older serial](checkgroups.md#applied-serials) is not checked, and counts nowhere). |
| `group_proposals` | The number of [unknown groups](cli.md#unknown-groups) that gonn proposes, or `null` with `group_proposals_error`. |
| `control_messages_waiting` | The number of control messages that wait for your decision, or `null` with `control_messages_waiting_error`. |
| `moderator_mail` | A latency: the time that the mail server took for posts to moderators. |
| `reader_commands` | A list per [group of commands](metrics.md#commands-of-newsreaders): `command`, `ok`, `busy`, `failed`, `aborted`, and `time`, a latency, only for `article`, `overview`, `search` and `list`. |
| `web_apps` | The requests to the [admin interface and the interface for peers](metrics.md#requests-to-the-other-apps): `app`, `ok`, `refused`, `failed`, `aborted`. |
| `web_reader` | The [web newsreader](metrics.md#web-reader-results): `requests` (`ok`, `refused`, `failed`, `aborted`), `running`, `over_limit` (`user`, `site`), `menu` (a latency), `sessions_active`, `databases_open`, and `calls`, a list of `{"call", "requests", "duration"}` with the same for each call; `duration` is a latency. |
| `filing` | `batches`, `items`, `busy_seconds`, and `batch`, the latency of a batch. |
| `spools` | A list of `{"name", "syncs", "sync_seconds", "sync"}` per buffer; `sync` is a latency. |
| `metabufs` | A list of `{"name", "size_bytes", "written_bytes"}` per metabuf, in configuration order: what the articles in its active buffers can fill, and what articles took in it since the start. |
| `sync_rounds`, `sync_round_waiting`, `sync_round_overdue_seconds`, `sync_round` | Finished sync rounds, the reader posts waiting for a round that has not started, for how many seconds a round has been running or due, and the latency of a round. |
| `databases` | A list of `{"database", "peer", "syncs", "sync"}`: `database` is `articles`, `metadata` or `queue`, and `peer` names a queue's peer and is left out for the others. |
| `article_store` | `size_bytes`, `log_written_bytes`, `flush_written_bytes`, `compaction_written_bytes` and `compaction_debt_bytes`, as in the [article store's series](metrics.md#article-store). `size_bytes` and `compaction_debt_bytes` can be `null`, with `size_bytes_error` or `compaction_debt_bytes_error`. |
| `legacy_peers` | A list per [legacy peer](cli.md#legacy-peers): `name`, `from`, where it connects from (`[]` if it does not feed you), and `outbound`, the address where gonn feeds it (`""` if it does not). |
| `inbound` | A list per peer with an inbound agreement: `name` and `aborted`, the articles that it began to send and did not end. |
| `outbound` | A list per peer with an outbound agreement: `name`, `accepted`, `refused`, `deferred`, `not_queued`, `aborted`, the offers that gonn ended, `failures` by [step](metrics.md#failed-connections-to-a-peer), `dropped` by [reason](metrics.md#prometheus-series), `waiting` (`null` with `waiting_error` when the queue cannot be read), `open_connections`, and `round_trips`, by command. |
| `storage.metabufs` | In configuration order: `name`, `members` (names), `articles` (`null` until the first count), `oldest` and `newest` (`{"arrived", "posted"}`, `null` when there is none), `current_member` (`null` when no member is active), `horizon` (history ID, 0 while nothing is overwritten), `horizon_arrived` (`null` when there is none). |
| `storage.buffers` | Each buffer once, in the order the text shows them: `name`, `metabuf` (`""` for none), `state` (`active` or `retired`), `capacity_bytes` (file size), `used_bytes` of `data_bytes` (the data area; the text's fill is their ratio), `articles`, `oldest`, `newest`, `current`, `auto_remove`, `ready_for_removal`. |

## `gonn config show`

`gonn config show --sources --output json` describes every setting. Without `--sources` there is no JSON.

```json
{
  "settings": [
    {
      "key": "articles.max-bytes",
      "kind": "integer",
      "default": "131072",
      "description": "Largest article accepted from peers or readers, in bytes.",
      "value": "200000",
      "source": "env",
      "set_by": "GONN_ARTICLES_MAX_BYTES",
      "change": "live",
      "waiting": "300000",
      "secret": false,
      "web": true
    }
  ],
  "paths": [
    {
      "key": "paths.storage",
      "kind": "path",
      "default": "storage",
      "description": "Directory for all data: buffers, article store, metadata, the peers' queues, the header file and the web readers' databases.",
      "value": "/srv/gonn",
      "source": "site.yaml",
      "change": "restart",
      "secret": false,
      "web": false,
      "web_refusal": "it names a file that gonn reads or a program that it runs"
    }
  ]
}
```

`paths` has the keys below [`paths`](site-yaml.md#paths), which only `site.yaml` sets, with the same fields. The text form does not list them.

| Field | Meaning |
|---|---|
| `key`, `description` | The name in [`site.yaml`](site-yaml.md), and what the setting does. |
| `kind` | `string`, `address`, `boolean`, `integer`, `integer or 0`, `duration`, `size` or `size or 0`, and for a path `path`. |
| `default` | The default, or what `gonn init` writes. `""` if there is none, or if it follows from something else. |
| `value` | The value in use, always a string, as in the text form: durations as `1m30s`, and sizes in bytes. |
| `source` | `flag`, `env`, `site.yaml` or `default`. |
| `set_by` | The flag or variable that gives the value. Left out if neither does. |
| `change` | How a change takes effect: `live` with `config set` or a reload, `reload` after an edit of `site.yaml`, `restart` at the next start. |
| `waiting` | The value in `site.yaml`, if that is not in use, because a flag or variable comes before it, or it needs a reload or a restart. `default` is a default that follows from something else. Left out if nothing waits. |
| `secret` | Whether the setting names the file of a secret. |
| `web`, `web_refusal` | Whether the web admin interface may change the setting, and if not, why. `web_refusal` is left out if it may. |

`site_yaml_error`, beside `settings`, says why `site.yaml` cannot be read as it is now, and no setting has `waiting` then. It is left out if there is no error.

## `gonn storage buffer list`

`gonn storage buffer list --output json` has the same rows as the text table:

```json
{
  "metabufs": [
    { "name": "default", "members": ["default", "old"] },
    { "name": "idle", "members": [] }
  ],
  "buffers": [
    { "name": "default", "metabuf": "default", "capacity_bytes": 1073741824, "state": "active", "auto_remove": false, "ready_for_removal": false, "retained_articles": 120 },
    { "name": "old", "metabuf": "default", "capacity_bytes": 1073741824, "state": "retired", "auto_remove": true, "ready_for_removal": false, "retained_articles": 3 }
  ]
}
```

`metabufs` is in configuration order with its members in order, an empty metabuf included. `buffers` holds each member once, in the same order. `capacity_bytes` is the buffer's size. `state` is `active` or `retired`; `auto_remove` and `ready_for_removal` are only `true` for a retired buffer, and make up the text's write state. `retained_articles` is the count of articles the buffer still holds.

`gonn storage buffer list <name> --output json` lists the articles the buffer retains:

```json
{
  "buffer": "default",
  "articles": [
    { "message_id": "<a1@example.net>", "posted": "2026-11-29T12:34:56Z", "posting_cutoff": "2027-02-27T12:34:56Z" }
  ]
}
```

`posting_cutoff` is the posting time plus `articles.history-window`.

## `gonn storage rule list`

`gonn storage rule list --output json` has the storage configuration in effect, and the one that `gonn storage sync` would make of it. The text form shows only the rules of both.

```json
{
  "active": {
    "rules": [{ "name": "default", "groups": "*", "to": "default" }],
    "metabufs": [{ "name": "default", "members": ["default"] }],
    "buffers": [{ "name": "default", "capacity_bytes": 1073741824, "state": "active", "auto_remove": false }]
  },
  "proposed": {
    "rules": [
      { "name": "local", "groups": "local.*", "to": "local" },
      { "name": "default", "groups": "*", "to": "default" }
    ],
    "metabufs": [
      { "name": "default", "members": ["default"] },
      { "name": "local", "members": ["local"] }
    ],
    "buffers": [
      { "name": "default", "capacity_bytes": 1073741824, "state": "active", "auto_remove": false },
      { "name": "local", "capacity_bytes": 10737418240, "state": "active", "auto_remove": false }
    ]
  }
}
```

`proposed` is `null` if nothing is staged that would change something. Otherwise it is the whole configuration after the sync, not only what is new. `rules` are in the order in which gonn asks them; the first that takes one of an article's groups decides, and `to` is its metabuf, or `trash`. `metabufs` have their members in order, as in [`buffer list`](#gonn-storage-buffer-list). A sync puts a new member of a metabuf in use directly after the current one, so it may end at another place than here. `state` is `active` or `retired`. `capacity_bytes` is `null`, with `capacity_bytes_error`, for a staged size that somebody wrote by hand and that is none.

## `gonn search status`

`gonn search status --output json` has the values of the [text form](cli.md#gonn-search). A *latency* is that of [`gonn stats`](#gonn-stats).

| Field | Meaning |
|---|---|
| `enabled` | Whether `search.enabled` is on. |
| `state`, `reason` | `off`, `rebuilding`, `following`, `paused` or `failed`, and why it is paused or failed, or why the last file was deleted and is made again, else `""`. |
| `complete` | Whether the file has all articles but the latest. |
| `rows`, `size_bytes`, `segments` | The size of the file. |
| `oldest_arrived`, `newest_arrived` | When the first and the last article in the file arrived, `null` in an empty file. |
| `behind_articles`, `lag_seconds` | How far the file is behind, `null` while search is off. If they cannot be read they are `null` too, with `behind_articles_error` and `lag_seconds_error`. |
| `damaged_blocks`, `missing_segments` | Parts of the file in which searches find nothing. |
| `unreadable_articles` | Articles the file lacks because the disk failed to read them. |
| `rebuild` | The new file while the file is made again, else `null`: `started`, `rows`, `size_bytes`, and `behind_articles`, the articles it has yet to look at. All other fields are about the file in use. |
| `searches`, `threads` | `ok`, `failed`, `aborted`, and `duration`, the latency of those with the result `ok`. |

## `gonn spam status`

```json
{
  "checks": [
    { "check": "crosspost", "mode": "drop", "limits": [{ "setting": "spam.crosspost-limit", "value": 14 }], "hits": { "last_day": 3, "last_week": 41, "dropped_last_day": 3, "dropped_last_week": 3 } },
    { "check": "binary", "mode": "report", "limits": [], "hits": { "last_day": 0, "last_week": 2, "dropped_last_day": 0, "dropped_last_week": 0 } },
    { "check": "body", "mode": "report", "limits": [{ "setting": "spam.body-limit", "value": 5 }, { "setting": "spam.body-followup-limit", "value": 10 }], "hits": { "last_day": 120, "last_week": 310, "dropped_last_day": 0, "dropped_last_week": 0 } },
    { "check": "sender", "mode": "report", "limits": [{ "setting": "spam.sender-limit", "value": 20 }], "hits": { "last_day": 95, "last_week": 95, "dropped_last_day": 0, "dropped_last_week": 0 } },
    { "check": "host", "mode": "report", "limits": [{ "setting": "spam.host-limit", "value": 20 }], "hits": { "last_day": 0, "last_week": 0, "dropped_last_day": 0, "dropped_last_week": 0 } }
  ],
  "rule_hits": { "last_day": 1, "last_week": 7, "dropped_last_day": 0, "dropped_last_week": 6 },
  "exempt_moderated": true,
  "binary_groups": "",
  "floods": {
    "running": 1,
    "largest": [
      {
        "check": "body", "peer": "upstream", "account": "",
        "first": "2026-12-30T13:41:07.2Z", "last": "2026-12-30T14:05:51.9Z",
        "articles": 95, "dropped": 0, "drops_now": false, "limit": 5
      }
    ]
  },
  "rules": { "total": 3, "over": 1, "most_hits": ["casino", "poker", "old"] },
  "peers": [{ "name": "upstream", "reported": 214, "dropped": 9 }],
  "without_copies": null
}
```

`checks` has every check of [the spam filter](nntp-responses.md#the-spam-filter), with its mode (`off`, `report` or `drop`) and the limits that you can set. `exempt_moderated` and `binary_groups` are [the settings](site-yaml.md#spam) of these names. These are the values in use, also if a flag or variable sets them.

`hits` has the articles and posts that the check hit in the last day and the last week, and `rule_hits` those that your rules hit. An article counts once for each check. Both times are counted in full hours, with the one that runs now. `dropped_last_day` and `dropped_last_week` are those among them that the check or rule wanted to drop; the others were only reported. The numbers survive a restart.

| Field | Meaning |
|---|---|
| `floods.running` | How many [floods](../handbook/19-spam-filter.md#floods) run now. After a restart, one that goes on begins again. |
| `floods.largest` | At most 20 of them, the largest first. |
| … `peer`, `account` | Who sent the first article. The other one is empty. |
| … `articles`, `dropped` | The articles over the limit since the flood began, and how many of them did not get in, whatever check or rule decided that. |
| … `drops_now` | `true` if the latest article did not get in. |
| `rules.total`, `rules.over` | Your [rules](cli.md#spam-rules), and those past their last day. |
| `rules.most_hits` | The 50 rules with the most hits, which the [history of metrics](metrics.md#the-history-of-metrics) has. |
| `peers` | Hits on the articles of each peer that may send any, since the start. An article counts once for each check. |
| `without_copies` | `null`, unless gonn drops articles and has [no place for the copies](cli.md#the-group-spam). Then `check` or `rule` is what drops them, with the other one empty, and `reason` says why there is no place. |

## `gonn spam list`

```json
{
  "hits": [
    {
      "time": "2026-12-30T08:14:07.51Z",
      "message_id": "<c7@example.net>",
      "check": "body", "rule": "", "count": 31, "limit": 5, "action": "report",
      "result": "dropped", "peer": "upstream", "account": "", "earlier": 0,
      "sender": "Joe <joe@example.net>", "subject": "Our casino", "unreadable": false
    }
  ],
  "found": 212
}
```

`hits` has the [hits](cli.md#the-list-of-hits), the latest first, and `found` how many there are without `--limit`. An article with several hits is there several times.

| Field | Meaning |
|---|---|
| `check`, `rule` | The check that hit, or `rule` and the name of your rule. |
| `count`, `limit` | The count and the limit that it is above. Both are 0 if there is nothing to count. |
| `action` | What the check or rule says: `report` or `drop`. |
| `result` | What became of the article: `accepted`, `junk`, `dropped`, `rejected`, or for a post of a reader `refused` or `forwarded`. |
| `peer`, `account` | Who sent the article. The other one is empty. |
| `earlier` | For the oldest hit of a flood in the list, how many hits like it came before and are no longer there. Else 0. |
| `sender`, `subject` | From the article, `null` if it is gone or `unreadable`. Characters that act without being seen are written as `[U+202E]`. |
| `unreadable` | `true` if the article is here, but could not be read from the disk. |

## `gonn spam show`

```json
{
  "message_id": "<c7@example.net>",
  "result": "dropped",
  "known": true,
  "groups": ["spam"],
  "hits": [],
  "article": {
    "headers": [{ "name": "Subject", "value": "Our casino" }],
    "text": "Come to our casino.\n",
    "attachments": [{ "name": "a.png", "type": "image/png", "size": 4096 }]
  },
  "unreadable": false
}
```

`result` is as in `spam list`, or empty if gonn cannot tell. `known` says whether the Message-ID is in history. `groups` has the groups that the article is in. `hits` has the hits as in `spam list`, without `sender`, `subject` and `unreadable`. `article` is `null` if the article is not here, or if it could not be read from the disk; `unreadable` is `true` then. Its text is decoded, without the control characters that a terminal would obey, and cut after 1 MiB, with `[cut after 1 MiB]` as its last line. Characters that act without being seen are written as `[U+202E]`, also in the headers and the names of attachments. `--full` makes no difference.

## `gonn spam test`

```json
{
  "message_id": "<c7@example.net>",
  "result": "accepted",
  "accepted_by": "",
  "exempt": false,
  "hits": [{ "check": "body", "rule": "", "count": 32, "limit": 5, "action": "report" }]
}
```

`result` is what the filter would do: `accepted` or `dropped`. `accepted_by` is the `accept` rule that lets the article through, or empty. `exempt` is `true` if the filter leaves the article out, since all carried groups that it names are moderated. In both cases there are no hits.

## `gonn spam rule list`

```json
{
  "rules": [
    {
      "name": "casino",
      "field": "subject",
      "pattern": "casino|roulette",
      "action": "drop",
      "groups": "",
      "comment": "since October",
      "until": "",
      "over": false,
      "hits": 12,
      "last_hit": "2026-12-30T08:14:02.51Z"
    }
  ],
  "articles_cut": 0
}
```

`rules` has the [rules](cli.md#spam-rules) in the order of the file, with the keys that they have [there](site-directory.md#the-spam-rules). What a rule does not have is empty. `over` is `true` after its last day. `last_hit` is `null` without a hit. `articles_cut` counts the articles since the start that were not tried against all rules.

## `gonn spam rule try`

```json
{
  "rule": { "name": "casino", "field": "subject", "pattern": "casino|roulette", "action": "drop", "groups": "", "comment": "since October", "until": "" },
  "since": "2026-12-23T09:02:55.104Z",
  "articles": 48211,
  "exempt": 310,
  "unreadable": 0,
  "back_to": "2026-12-29T20:40:12.7Z",
  "complete": false,
  "found": 1,
  "hits": [
    {
      "time": "2026-12-30T08:14:07.318Z",
      "message_id": "<c7@example.net>",
      "groups": ["local.test"],
      "sender": "Joe <joe@example.net>",
      "subject": "Our casino"
    }
  ]
}
```

`rule` is the rule that was [tried](cli.md#trying-a-rule); without a name, the command described it. `since` is how far back the try was to go. `articles` is how many articles gonn looked at. The filter leaves `exempt` of them out, since all carried groups that they name are moderated. `unreadable` more could not be read. `back_to` is when the last of all these arrived, or `null` without any. `complete` is `false` if the try stopped there, at the limit or because it was interrupted. `hits` has the hits, the latest first, and `found` is their number. Characters in `sender` and `subject` that act without being seen are written as `[U+202E]`.

## `gonn reader list`

```json
{
  "readers": [
    { "username": "alice", "enabled": true, "groups": "", "moderates": "" },
    { "username": "bob", "enabled": false, "groups": "local.*,!local.review", "moderates": "", "posts_per_hour": 100, "moderated_posts_per_hour": 0 }
  ],
  "site_limits": { "posts_per_hour": 60, "moderated_posts_per_hour": 10 }
}
```

`readers` is sorted by username; `groups` is the account's group patterns and `moderates` those of the moderated groups it may approve posts for, as `nnrp/readers.yaml` has them. `posts_per_hour` and `moderated_posts_per_hour` are the account's own [post limits](site-yaml.md#post-limits), 0 for none; each is left out when the site's applies. `site_limits` has those of the site. No verifier, account ID or password appears.

## `gonn group junk list`

`gonn group junk list --output json` is `{"patterns": [...]}` in the order of the file, and with `--as-subscription` it is `{"subscription": "..."}`.

## `gonn group unknown list`

```json
{
  "proposal_count": 1,
  "groups": [
    {
      "name": "alt.example.new", "proposal": true,
      "articles": 4, "approved": 0, "authors": 3,
      "first": "2026-12-20T09:14:02Z", "last": "2026-12-28T17:40:11Z",
      "peers": ["upstream"], "message_id": "<a1@example.net>", "subject": "Hello",
      "newgroup": {
        "message_id": "<ng@example.org>", "received": "2026-12-21T10:00:00Z", "moderated": false,
        "description": "An example", "signature": { "state": "unsigned" }
      },
      "default": "create", "reason": "a newgroup waits for review", "hierarchy": "alt",
      "signed_hierarchy": false, "moderated": false, "maybe_moderated": false
    }
  ]
}
```

`groups` is sorted by name. `proposal_count` is the number of proposals, which are all in `groups`; with `--all`, `groups` has others too, with `proposal` `false`. A group without articles has no `first`, `last`, `message_id` and `subject`. `or_more_authors` is `true` if there may be more than `authors`, and else left out. `newgroup` is the message that waits, if there is one; its `signature` is that of `group control list`. `default` is `create`, `junk` (this group only) or `junk_hierarchy`. `hierarchy` is the first part of the name, or the pattern of the key if `signed_hierarchy` is `true`. `similar` is a carried group with nearly the same name, if there is one. `moderated` is what the `newgroup` says. `maybe_moderated` is `true` if all articles are approved and no `newgroup` waits.

## `gonn group list`

```json
{
  "groups": [
    { "name": "local.review", "moderated": true, "submission": "wrapped", "description": "Reviewed posts" },
    { "name": "local.test", "moderated": false }
  ]
}
```

`groups` is sorted by name. `submission` is the [submission form](cli.md#submission-form) of a moderated group, `wrapped` or `plain`, and left out for an unmoderated one. `description` is left out for a group without one.

## `gonn group show`

```json
{
  "name": "local.review", "moderated": true, "submission": "wrapped", "description": "Reviewed posts",
  "storage": { "rule": "default", "to": "default" },
  "moderator": { "address": "local-review@example.net" },
  "peers": [
    { "name": "downstream", "paused": false }
  ]
}
```

The first four fields are those of [`gonn group list`](#gonn-group-list). `storage` has the [rule](storage-yaml.md) for an article that is in this group alone, and `to` its metabuf, or `trash`. `moderator` is `null` for an unmoderated group. `address` is left out if there is none. `problem` says why gonn cannot mail posts to the moderator, and is left out if it can; it may be there beside an address. `peers` are those with an outbound feed whose effective subscription has the group, by name; `paused` is that of the feed.

## `gonn group control list`

```json
{
  "pending_count": 2,
  "pending_limit": 10000,
  "pending": [
    { "message_id": "<ng@example.org>", "command": "newgroup", "scope": "local.review", "moderated": true, "description": "Reviewed posts", "signature": { "state": "unsigned" },
      "sender": "Jo Doe <jo@example.org>", "posted": "2026-12-20T09:14:02Z", "received": "2026-12-20T09:15:40Z",
      "effect": { "kind": "change", "before": { "name": "local.review", "moderated": false }, "after": { "name": "local.review", "moderated": true, "submission": "wrapped", "description": "Reviewed posts" } } },
    { "message_id": "<cg@example.org>", "command": "checkgroups", "scope": "de.comp", "moderated": false, "serial": "2026121401", "new_hierarchies": ["de.comp"], "signature": { "state": "unknown key", "reason": "no key C25D3AD3B88DA9C1" },
      "sender": "de.admin <moderator@example.org>", "posted": "2026-12-14T06:00:00Z", "received": "2026-12-14T06:02:11Z" }
  ],
  "applied_checkgroups": [
    { "scope": "comp", "serial": "", "signed": "2026-12-01T20:00:02Z" },
    { "scope": "de.rec", "serial": "2026120101" }
  ]
}
```

`pending_count` counts every pending message, also those `--limit` leaves out of `pending`. `scope` is the group of a `newgroup` or `rmgroup`. `description`, `serial` and `new_hierarchies` are left out when the message has none. A stranger can name many hierarchies, so `scope` and `new_hierarchies` of a `checkgroups` have at most the first 20, or fewer if the names are long. If some are missing, `scope` has those that it includes before those that it excludes, and `scope_count` and `new_hierarchies_count` say how many there are; else these two are left out. A name of more than 497 bytes and a `serial` of more than 100 digits are cut too, and end in `…`. [`gonn group control show`](#gonn-group-control-show) has all of them. `signature` has the [state](cli.md#signatures), the fingerprint of the `key` if the signature is good, and a `reason` if there is more to say. `sender` is the `Sender` of the article, else its `From`, decoded. `posted` is its date, `received` when gonn listed it, and `signed` when it was signed, if the signature is good. What is not known is left out. `effect` is what approving the message would do now, and left out for a `checkgroups`. Its `kind` is `add`, `change`, `remove`, `none` if the group is already as the message wants it, or `refused`, with the reason in `refused`. `before` and `after` are the group, as in [`group list`](#gonn-group-list), and left out if it is not carried then. Serials are strings, since they may have any number of digits. `applied_checkgroups` is sorted by scope and holds the last [applied](checkgroups.md#applied-serials) `checkgroups` of each: its serial, `""` without one, and `signed`, when it was signed, left out if that is not known.

## `gonn group control show`

```json
{
  "message": { "message_id": "<cg@example.org>", "command": "checkgroups", "scope": "de.comp", "moderated": false, "serial": "2026121401", "signature": { "state": "unsigned" }, "sender": "de.admin <moderator@example.org>", "posted": "2026-12-14T06:00:00Z", "received": "2026-12-14T06:02:11Z" },
  "checkgroups": { "listed": 4, "skipped": 2, "add": 2, "remove": 1, "moderate": 1, "describe": 2 },
  "article": {
    "headers": [ { "name": "From", "value": "de.admin <moderator@example.org>" }, { "name": "Control", "value": "checkgroups de.comp #2026121401" } ],
    "text": "de.comp.lang.c\t\tDie Programmiersprache C. (Moderated)\nde.comp.lang.go\t\tDie Programmiersprache Go.",
    "cut": false
  }
}
```

`message` is the entry of `group control list`, but with the whole `scope`, `serial` and `new_hierarchies`, so without `scope_count` and `new_hierarchies_count`. `checkgroups` is there for a `checkgroups` only: how many groups it lists, how many of its lines gonn skipped, and the number of changes of each kind in its [script](../handbook/07-groups.md#the-checkgroups-script). `article` is the decoded article. Characters that act without being seen are written as `[U+202E]`. `cut` is `true` if a line, the header or the text was too long and is not shown whole. If gonn does not have the article, `article` is `null`, and `article_error` says why.

## `gonn group control key list`

```json
{
  "keys": [
    { "fingerprint": "5BB05288BF55194F667DC2AE16262825", "key_id": "7536EAB5D3033C99", "type": "RSA 1024", "algorithm": "RSA", "bits": 1024, "weak": true, "created": "1996-05-18T00:00:00Z", "user_ids": ["de.admin.news.announce"], "pattern": "de.*", "enabled": true }
  ]
}
```

`keys` is sorted by fingerprint. `pattern` is the list of group patterns the key is good for. `algorithm`, `RSA` or `DSA`, and `bits` are the two parts of `type`. `weak` is true for a key of fewer than 2048 bits, which is [too weak for new signatures](../handbook/15-security.md#control-messages) and counts all the same. In `user_ids`, characters that cannot be printed are replaced by `?`, and a long one is cut. `validity` is `"revoked"` or `"expired"`, and is left out for any other key. An expired key counts, a revoked one [does not](site-directory.md#the-keys-of-control-messages).

## `gonn group control key refresh`

```json
{
  "keys": [
    {
      "key": { "fingerprint": "8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7", "key_id": "FAFE7B550C18C8B7", "type": "RSA 4096", "algorithm": "RSA", "bits": 4096, "weak": false, "created": "2021-03-14T00:00:00Z", "user_ids": ["news.announce.newgroups"], "pattern": "comp.*,news.*", "enabled": true },
      "result": "not_found",
      "address": "https://ftp.isc.org/pub/pgpcontrol/PGPKEYS",
      "reason": "",
      "new": [
        {
          "key": { "fingerprint": "0123456789ABCDEF0123456789ABCDEF01234567", "key_id": "89ABCDEF01234567", "type": "RSA 4096", "algorithm": "RSA", "bits": 4096, "weak": false, "created": "2026-03-01T00:00:00Z", "user_ids": ["news.announce.newgroups"], "pattern": "comp.*,news.*", "enabled": true },
          "shown": "0123456789ABCDEF0123456789ABCDEF01234567 5f2c",
          "file": "mQINBA..."
        }
      ]
    }
  ]
}
```

`keys` has each key of the site as it is after the refresh, with the fields of [`gonn group control key list`](#gonn-group-control-key-list). `result` is `unchanged`, `updated`, `not_found`, `may_be_revoked`, `failed`, or `no_address` for a key that gonn does not know an address for. `address` is where it looked. `reason` says why it failed, or what else is wrong with what is there, and is else empty. `new` has other keys there that claim to be for the same hierarchy, and that the site does not have. **None is installed**, and `key` is what `--accept` would install. `file` is the key in base64, and `shown` is for the web admin interface.

## `gonn moderators show`

```json
{
  "set": true,
  "text": "local.*:news@example.net\n*:%s@moderators.isc.org\n",
  "unloaded": false
}
```

`text` is the list in use, with its comments. `set` is false if there is none, and true also for an empty one. `unloaded` is true if somebody has changed the file and gonn has not read that yet: until `gonn reload`, gonn does not save the list.

## `gonn motd show`

The message of the day, with the same fields as [`gonn moderators show`](#gonn-moderators-show).

## `gonn admin list`

```json
{
  "admins": [
    { "name": "kris", "enabled": true, "access": "full" },
    { "name": "zoe", "enabled": false, "access": "read-only" }
  ]
}
```

`admins` is sorted by name. `access` is `full` or `read-only`. No verifier, mark or password appears.

## `gonn admin log`

```json
{
  "entries": [
    { "id": 812, "kind": "change", "time": "2026-12-30T14:03:05Z", "by": "command", "user": "alice", "action": "group.apply", "about": ["local.a", "local.b"], "about_count": 2, "details": "changes=2" },
    { "id": 811, "kind": "change", "time": "2026-12-30T14:01:12Z", "by": "command", "action": "group.remove", "about": ["local.x"], "about_count": 1, "details": "", "error": "group \"local.x\" is not carried" }
  ]
}
```

`entries` has the latest first. `id` rises with each entry, and `--before <id>` lists what follows after it. `kind` is one of [`change`, `own`, `login` and `failed-login`](cli.md#the-kinds-of-entries). `by` is an admin, `command`, `gonn`, or `peer` or `reader` with a name. `user` is [who ran the command](cli.md#the-journal-of-changes), and left out if that is not known. `about` has the first 20 things that the change is about, and `about_count` the number of all. `details` is text for people. For `operator.expire` and `storage.check`, it is what they said when they were done. `error` says why the change failed, and is left out if it worked. `stopped` is `true` if it did not fail, but somebody stopped it, or gonn itself was stopped: `error` then says who, and how far it came. The fields `old` and `new` are [what a change replaced, and with what](cli.md#the-journal-of-changes), as text for people. `service` and `address` say where somebody logged in, and from where. `count` is how many logins or sessions the entry stands for, and `until` the time of the last. Each of these six is left out if the entry does not have it. The [command reference](cli.md#gonn-admin) says what is entered and what is left out, also [of logins](cli.md#logins-in-the-journal), where `by` is empty for a failed one.

## See also

- [Command reference](cli.md)
- [Metrics reference](metrics.md), for what the values of `gonn stats` mean
