# `checkgroups` messages

A `checkgroups` control message lists every group of one or more hierarchies. This page has the rules by which gonn reads one, lists it for review and tells old ones from new. [Chapter 7](../handbook/07-groups.md#checkgroups) of the handbook goes through an example, and explains the [script](../handbook/07-groups.md#the-checkgroups-script) that makes the changes. The commands are under [`gonn group`](cli.md#gonn-group).

## Pending `checkgroups`

A `checkgroups` control message (RFC 5537 §5.2.3, `Control: checkgroups [scope…] [#serial]`) from a feed is admitted like a `newgroup`: it must be in a carried group or have a [good signature](cli.md#signatures). It becomes pending for its scope:

- The scope is the hierarchies the Control header names, with `!<hierarchy>` excluding one. Without them, it is the top-level hierarchies of the listed groups. A group is inside the scope if its name equals a scope hierarchy or starts with it followed by a dot, and is not inside an excluded one. One entry is pending per scope; a header naming several hierarchies makes one entry for that set.
- Between messages with [signatures](cli.md#signatures) of the same worth, a higher serial replaces the pending entry for the scope; an equal or lower one is ignored. Serials may have any number of digits and are compared as numbers, leading zeros aside. One without a serial never replaces one with a serial (RFC 5537 §5.2.3). When the pending entry has no serial, a later `Date` replaces it and an equal or earlier one is ignored.
- A body over `GONN_CHECKGROUPS_MAX_BYTES` (1 MiB) or `GONN_CHECKGROUPS_MAX_LINES` (20,000) is not listed, nor is a Control header with an invalid scope or serial, nor one that leaves no scope. A scope of more than 1,000 hierarchies, those with a `!` included, is not read either: a real one names a few.
- The body is the `application/news-checkgroups` entity (RFC 5537 §4.3), the whole body or a part of a `multipart/mixed` body, with its transfer encoding undone. A body without MIME structure, or of another type, is read whole. A `multipart/mixed` body without such a part is not listed. Malformed `Content-Type` parameters are ignored unless the type is multipart.
- A `checkgroups` that cannot be read, because of its MIME structure, transfer encoding, scope or serial, is not listed, and gonn logs `checkgroups not read, not listed` with its Message-ID and the reason. One over the limits is not logged.
- Each body line is a group name, blanks and a description. A line ending in ` (Moderated)` lists a moderated group. A description must follow the [rules](cli.md#group-descriptions). One that breaks them is dropped, the group stays listed, and gonn logs `checkgroups descriptions not used` with their count. The others are stored with the pending entry. Lines whose name breaks the group-name rules, that repeat a group, or whose group is outside the scope are skipped and counted.
- It is listed even when it would change nothing; the [script](../handbook/07-groups.md#the-checkgroups-script) then holds no change lines.
- The stored group lists of all pending `checkgroups` are capped at `GONN_MAX_PENDING_CHECKGROUPS_BYTES` (64 MiB) together. Past it, a `checkgroups` is not listed, as with a full list ([environment](environment.md#control-messages)).

## Lists that no header announces

Signatures cover the body of a `checkgroups`, but often not its `Content-Type` and `Content-Transfer-Encoding`. If they are missing or say something else than their author wrote, the body would be read as plain text. So gonn also looks for these in the body of a signed `checkgroups`:

| Header that is not signed | What gonn looks for |
|---|---|
| `Content-Type` | Parts: a line with `--` and a boundary, and below it a header field that begins with `Content-`, or later the closing line of that boundary |
| `Content-Transfer-Encoding`, if the body has no parts | A body that can be read as base64 or `quoted-printable` |

If the list found there has another scope, other groups or another moderation than the body as its headers announce it, a [genuine message](cli.md#genuine-messages) is left for review with the reason, and the list found is the pending one. Other descriptions make no difference. If the body has parts, but no `application/news-checkgroups` in them that gonn can read, or more than five different boundaries, the message waits too, with the list as the headers announce it. A message that says the same in each way takes effect.

`X-PGP-Sig` says which headers are signed. A signed `Content-Type` counts as it is. If a signed `Content-Transfer-Encoding` names an encoding, but the type is plain text, which gonn does not decode, gonn compares the list with the decoded one in the same way.

## Applied serials

When a `checkgroups` with a serial is recorded as applied (`group control approve --applied`, the last command of its [script](../handbook/07-groups.md#the-checkgroups-script), or its page in the [admin interface](../handbook/07-groups.md#a-checkgroups-in-the-browser)), gonn records the scope and the serial in `metadata.sqlite`, and when the message was signed if it had a good signature. It does the same when a [genuine](cli.md#genuine-messages) one takes effect. A later `checkgroups` for the same scope with a smaller serial, or without one, is not listed (RFC 5537 §5.2.3). gonn files and relays the article and logs, with `serial=none` for one without a serial:

```text
INFO checkgroups older than the applied one, not listed message-id=<cg-old@example.net> scope=de.comp serial=2026110101 applied-serial=2026120101
```

One with an equal or larger serial is listed under the rules above. The scope must be the same set of hierarchies and exclusions: a serial applied for `de` does not hold back a `checkgroups` for `de.comp`. `group control ignore` records nothing, and neither does `--applied` for a `checkgroups` without a serial and a good signature. `group control list` shows the recorded serials.

Applying a `checkgroups` with a larger serial replaces the recorded one. If you applied one with a wrong, too large serial, or a hierarchy's maintainer starts again at a smaller number, the hierarchy's messages are not listed any more, and the `INFO` line is the only sign. `group control forget` removes the serial:

```console
$ gonn group control forget --site /var/lib/gonn de.comp
forgot checkgroups de.comp #2026120101
```

From then on, any `checkgroups` for the scope is listed, replays of old ones too, until you apply one with a serial. Messages that arrived while the serial held them back are not listed afterwards: wait for the next one, or make the changes with `group apply`.

## See also

- [Signatures](cli.md#signatures) and [genuine messages](cli.md#genuine-messages), which take effect without a review
- [Settings for control messages](environment.md#control-messages)
- [Command reference](cli.md)
