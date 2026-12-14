# Command reference

Every `gonn` command and flag, as of the current code. `gonn <command> --help` prints the same usage lines. This page was written from that output; regenerate it when commands change.

## Global

```text
gonn [command] [--site <dir>]
```

| Flag | Default | Meaning |
|---|---|---|
| `--site <dir>` | `.` | The site directory. Every command takes it. |

Commands other than `init` and `serve` talk to the running daemon through its control socket. Run them as the daemon user. They fail with `find the running site: ...` if the daemon is not running.

Commands that read a password (`--password-file`) prompt without echo when the flag is absent and standard input is a terminal. With `--password-file <file>` they read the first line of the file; with `--password-file -`, the first line of standard input. Passwords are 1 to 1024 bytes of UTF-8 without NUL or line breaks.

Group patterns use the syntax in [chapter 7](../handbook/07-groups.md#group-patterns). Quote them in the shell.

## Site

| Command | Does |
|---|---|
| `gonn init [--tls-cert <file> --tls-key <file>]` | Create a site: `site.yaml`, a self-signed certificate for `localhost` (unless both flags are given), a 1 GiB `default` buffer, and the `peers` directory. Refuses an existing site. |
| `gonn serve` | Run the daemon in the foreground. Prints `gonn ready` when listening; logs to standard error. Stops cleanly on SIGTERM or SIGINT. |
| `gonn stats` | Listener addresses and counters ([metrics reference](metrics.md)). |
| `gonn reload` | Re-read `site.yaml`, `groups.yaml`, `readers.yaml`, `storage.yaml` rules, peer files, and the certificate; apply all or nothing. A `pending:` list in `groups.yaml` moves to `metadata.sqlite`, as at start. |

## `gonn operator`

| Command | Does |
|---|---|
| `operator config show` | Print the active `site.yaml` settings. |
| `operator config set <setting> <value>` | Validate, apply, and save one setting ([`site.yaml` reference](site-yaml.md)). An empty value turns off a listener address or clears `mail-complaints-to`. |
| `operator expire` | Run expiry now and print what it cleared. |
| `operator group add <name> [--moderated]` | Carry a group. |
| `operator group list` | List carried groups: name, then `moderated` or `unmoderated`. |
| `operator group moderate <name> <true\|false>` | Change a group's moderation state. |
| `operator group remove <name>` | Stop carrying a group. |
| `operator group apply` | Apply many changes from stdin with one write to `groups.yaml`. One change per line: `add <name> [moderated]`, `remove <name>` or `moderate <name> true\|false`. Blank lines and text from `#` to the end of a line are ignored; each group may appear on one line only. Every line is checked against the catalogue first; if any fails, nothing changes and every failing line is named with its line number. Prints the number of changes. A batch must fit one control request (8 MiB). |
| `operator controlmsg list [--limit <n>]` | Print a count line, `pending: <n> of at most <limit>` (with `, listing the oldest <n>` when `--limit` cuts the list), then the pending `newgroup` and `rmgroup` proposals, oldest first, one per line: Message-ID, a tab, the command, the group, and `moderated` for a moderated `newgroup`. At most one is pending per command and group; a newer one replaces the older. The limit is `GONN_MAX_PENDING_CONTROLS` ([environment](environment.md#control-messages)). |
| `operator controlmsg approve <message-id>` | Apply a proposal to the catalogue. |
| `operator controlmsg ignore <message-id>` | Dismiss a proposal. |

## `gonn storage`

Changes to cycbuffs, metabufs, and rules are staged in `storage-proposed.yaml` and take effect with `storage sync`. Retiring, draining, and removing cycbuffs act at once. See [chapter 6](../handbook/06-storage.md).

| Command | Does |
|---|---|
| `storage metabuf add <name>` | Stage an empty metabuf. |
| `storage metabuf remove <name>` | Stage the removal of a metabuf that has no members and that no rule names. |
| `storage buffer add <name> --size <size> [--metabuf <m>]` | Stage a new cycbuff as a member of metabuf `<m>`, which must exist in the staged configuration. Without `--metabuf`, it joins the metabuf of its own name, staged too if needed. Size in `KiB`, `MiB`, or `GiB`. |
| `storage buffer list` | List cycbuffs grouped by metabuf: metabuf, member, capacity, write state, retained articles. |
| `storage buffer list <name>` | List a cycbuff's retained articles: Message-ID, posting date, posting cutoff. |
| `storage buffer retire <name>` | Close a cycbuff to new writes and take it out of its metabuf's rotation. Refused for the last active member of a metabuf a rule names. |
| `storage buffer drain <name>` | Make every article in the cycbuff unavailable at once, clear their references, and print how many. Works on active cycbuffs too, without confirmation. |
| `storage buffer remove <name>` | Delete a retired cycbuff that no article refers to. |
| `storage buffer remove --automatic <name>` | As above if ready; otherwise mark it to be deleted as soon as it is. |
| `storage buffer cleanup` | Delete every ready retired cycbuff, and report those kept. |
| `storage rule set <name> --groups <patterns> --to <metabuf\|trash> [--before <rule>]` | Stage a new or changed rule. New rules go before the final catch-all unless `--before` is given. |
| `storage rule remove <name>` | Stage the removal of a rule. |
| `storage rule list` | Show active rules and staged changes. |
| `storage sync` | Create staged cycbuffs, then activate the staged configuration. New members of a metabuf in use go after its current member and become current. |

## `gonn peer`

See [chapter 8](../handbook/08-peers.md) and [chapter 9](../handbook/09-subscriptions.md).

| Command | Does |
|---|---|
| `peer list` | List peers: name, then `inbound`, `outbound`, `inbound,outbound`, or `inactive`. |
| `peer status <peer>` | Each direction's state and login, queue size, transfers in progress. |
| `peer inbound set <peer> <username> [--password-file <file>]` | Create the inbound agreement, or replace its login. |
| `peer inbound remove <peer>` | Remove the inbound agreement. |
| `peer outbound set <peer> <host:port> <username> [--password-file <file>] [--tls-mode implicit\|starttls] [--tls-ca <file>] [--tls-name <name>]` | Create the outbound agreement, or change it. TLS options left out keep their values; an empty value clears one. `--tls-ca` is relative to the site directory unless absolute. |
| `peer outbound remove <peer>` | Remove the outbound agreement. |
| `peer pause <peer> [inbound\|outbound\|all]` | Pause one direction, or both (the default). |
| `peer resume <peer> [inbound\|outbound\|all]` | Resume. |
| `peer purge <peer>` | Discard every article waiting for the peer. |
| `peer subscription limit <peer> <patterns>` | Set the groups you allow the peer. |
| `peer subscription request <peer> <patterns>` | Set the groups the peer wants. |
| `peer subscription show <peer>` | Show limit, request, and the effective patterns. |
| `peer user add <peer> <username> [--password-file <file>]` | Create a management login for the peer's subscription. |
| `peer user list <peer>` | List the peer's management logins. |
| `peer user rotate <peer> <username> [--password-file <file>]` | Replace a management login's password. |
| `peer user remove <peer> <username>` | Delete a management login. |

Peer names: 1 to 128 lowercase letters, digits, `.`, `-`, `_`, starting with a letter or digit. Usernames: 1 to 255 printable ASCII characters without spaces or `:`, unique across all peers' inbound and management logins.

## `gonn user`

Reader accounts. See [chapter 10](../handbook/10-readers.md). These commands print nothing on success.

| Command | Does |
|---|---|
| `user add <username> [--groups <patterns>] [--password-file <file>]` | Create an account. Without `--groups`, it sees no groups. |
| `user list` | List accounts: name, `enabled` or `disabled`, patterns. |
| `user groups <username> <patterns>` | Replace an account's patterns. |
| `user rotate <username> [--password-file <file>]` | Replace the password. |
| `user disable <username>` | Block logins and end open sessions. |
| `user enable <username>` | Allow logins again. |
| `user remove <username>` | Delete the account and its post ownership. |

## Not provided

There is no `version`, `help` for configuration keys, `peer remove`, `user import`, `operator cancel`, `backup`, or log-level command. See the gaps list in [docs/README.md](../README.md).

## See also

- [`site.yaml` reference](site-yaml.md)
- [Environment variable reference](environment.md)
- [Site directory reference](site-directory.md)
