# Security review of the whole admin interface

Reviewed on 2026-12-30: all 109 calls that `internal/adminapi` registers, of stages 1 to 4, against [ADR 0003](../../2026-12-30-web-admin/adr/0003-what-only-the-commands-can-do.md). By reading, with tests, and with requests to a real daemon on localhost. The [review of stage 1](../../2026-12-30-web-admin/security-review.md) has the login and the sessions in detail; this one does not repeat them.

**A stolen session can damage the news site, but found no way to run a program, read a file, learn or redirect a stored password, or keep the operator out.** Two defects were found and are mended. Eight points are left, with reasons.

| | Rank | Finding | State |
|---|---|---|---|
| [U-1](#u-1) | low | Errors told the browser paths of the server | mended, `9c03520c` |
| [U-2](#u-2) | low | The address and TLS name of a peer took escape characters | mended, `0b857b27`, `334ad55a` |
| [L-1](#left) | low | A session can push all older entries out of the journal in seconds | left; the log keeps them, and the handbook says so |
| [L-2](#left) | low | A session can send mail through gonn's account to any address | left; it belongs to the function |
| [L-3 to L-8](#left) | note | | left |

## Findings

<a id="u-1"></a>

### U-1: Paths in errors (low, mended)

**What.** With a broken or unreadable file, the answers of `POST /reload`, of the settings, and of every change that is refused because of an edit not yet loaded, named the file with its whole path. So did `site_yaml_error` and the errors in the journal.

**Evidence.** Requests to a daemon whose `groups.yaml` was unreadable, whose `site.yaml`, `groups.yaml` and `storage-proposed.yaml` were broken in turn, and whose directories were read-only. No password was in any answer.

**Mend.** `respondToWeb` takes the directories out of each text, error and `*_error` field on the way to the browser, and leaves the name of the file. The log and `gonn admin log` keep the whole text. The same requests now show no path. Tests in `cmd/gonn/web_words_test.go`, seen failing before.

<a id="u-2"></a>

### U-2: Escape characters in a peer's address (low, mended)

**What.** The host and the TLS name of a peer took ESC and characters that turn the text round. `gonn peer list` prints them, so a session could have acted on the terminal of the operator.

**Mend.** Only visible ASCII characters are taken, from the web and from the commands. Four cases in `TestNewRegistryRefusesAnInvalidPeer`, seen failing before.

<a id="left"></a>

## Left, and why

- **L-1: The journal can be flooded.** About 1,200 refused changes a second are possible, and it keeps 10,000 entries. Each is also in the log. A limit for each account would also have to cover the commands of a script. The handbook tells the operator to look in the log.
- **L-2: Mail to any address.** The mail check sends a fixed text to an address of the caller's choice. With the moderators list and a reader account of their own, somebody can also send posts of their own by mail, through the same account. Both follow from the functions that the stories want. Each step is in the journal.
- **L-3: What a session makes outlives it:** readers, peers, logins of peers, and control keys. A key adds and removes groups without any login. The handbook lists them under "After a break-in".
- **L-4: Words of the system for full access.** Without paths, but with the reason: "permission denied" in the journal, `dial tcp [::1]:587: connect: connection refused` in the mail check, `exec: "gpg1": executable file not found in $PATH` on Control keys, and the errors of failed stores. The operator needs them. The mail check can only reach the server in `mail.server`, which the web cannot change, so it is no port scanner. Read-only accounts get none of this.
- **L-5: Values of settings that name files are shown** to full access, as ADR 0003 decides. Of a file with a password, only whether it is set.
- **L-6: Descriptions of groups may have control characters above 127** and characters that turn the text round, and `gonn group list` prints them as they are. They come from control messages of others too, long before this interface. Refusing them at load could stop a site that has them. The web isolates each name and text with `<bdi>`.
- **L-7: The web can switch itself off or move,** by `web.admin`, `web.enabled` and `web.address`, and open listeners to other addresses. A command undoes it. The page says beforehand what is cut off.
- **L-8: gonn does not log successful logins** (N-1 of the first review, still so). Now that a session can change the site, this weighs more. It is a decision for the operator.

## The calls

All are below `/admin/api`. "Mark" is what the page saw; a change is refused with `changed` if the thing is different by then.

**For read-only accounts too: 8 calls.** `GET /site`, `/attention`, `/overview`, `/stats`, `/metrics/history` give statistics. `POST`, `GET` and `DELETE /session` log in, tell who one is, and log out. A read-only session got `403` for each of the others.

**For full access only:**

| Calls | Effect | Guard against a stale page |
|---|---|---|
| `GET` on `/journal`, `/jobs`, `/jobs/{id}`, `/connected`, `/maintenance`, `/settings`, `/settings/{setting}`, `/storage`, `/storage/plan`, `/storage/rules\|metabufs\|buffers/{…}`, `/moderators`, `/motd`, `/control-keys`, `/control-keys/{key}`, `/control-messages…`, `/groups…`, `/unknown…`, `/junk-list`, `/peers`, `/peers/{peer}`, `/reader-accounts`, `/reader-accounts/{reader}` | Read only | none needed |
| `POST /patterns/try`, `/control-keys/look`, `/moderators/address` | Read only: an answer about what was sent | none needed |
| `DELETE /jobs/{id}` | Stops a job that can be stopped | the id of the job |
| `POST /maintenance/check`, `/mail/check` | Checks; a test mail | none needed |
| `POST /maintenance/expiry`, `/maintenance/header-file` | Removes what is past its time; makes the header file again | unmarked: nothing shown matters |
| `PUT /settings/{setting}` | Changes a setting that the web may change | mark |
| `POST /reload` | Loads the files | unmarked: no page shows them in full |
| `PUT /moderators`, `POST /moderators/clear`, `PUT /motd`, `POST /motd/clear` | The text | mark |
| `PUT` and `DELETE /control-keys/{key}`, `POST …/enable`, `/disable`, `/pattern` | One key | mark; the import also compares the file with what was shown |
| `POST /control-keys/defaults` | Adds the keys of gonn | unmarked: it changes no key that is there |
| `POST /control-messages/approve`, `/ignore` | Decides on messages | a mark for each |
| `POST /control-messages/{message}/checkgroups` | Changes the chosen groups | the action compares, under its lock |
| `POST` and `DELETE /groups/{group}`, `POST …/description`, `/moderation` | One group | mark |
| `POST /unknown/{proposal}/create`, `/junk`, `/junk-hierarchy` | Creates or junks | mark |
| `POST /unknown/{proposal}/create-like` | Creates several groups | the action compares, under its lock |
| `POST /junk-list/add`, `/remove` | The lines named | unmarked: the rest stays |
| `POST /peers/{peer}/pause`, `/resume`, `DELETE …/queue`, `DELETE /peers/{peer}` | One peer | mark |
| `POST` and `DELETE /peers/{peer}/outbound`, `/inbound`, `/legacy/outbound`, `/legacy/inbound`; `POST …/path-identities`, `/limit`, `/request` | The feeds of a peer | mark |
| `POST` and `DELETE /peers/{peer}/logins/{login}`, `POST …/password` | A login of its staff | mark |
| `POST` and `DELETE /reader-accounts/{reader}`, `POST …/password`, `/groups`, `/moderates`, `/limits`, `/enable`, `/disable` | One reader | mark |
| `POST`, `PUT` and `DELETE` on `/storage/rules\|metabufs/{…}`, `POST /storage/buffers/{buffer}` | Staged only | mark |
| `POST /storage/apply`, `/discard` | Applies or drops what is staged | the action compares, under its lock |
| `POST /storage/buffers/{buffer}/retire`, `/drain`, `/remove`, `/remove-when-empty` | At once, and for good | mark |

## What was checked, and how

| Question | Result | Evidence |
|---|---|---|
| Does each call need a session? | Yes, `401` | A script sent all 109 calls to a daemon; `TestEachCallIsGuarded` |
| Can another site send one? | No, `403` for another site, another host of the same site and a foreign `Origin` | The same script |
| Does a read-only account reach only statistics? | Yes | The same script; its answers have no address, path or system text |
| Is a stored password, verifier or key in an answer? | No | A script searched every `GET` for all secrets of the site, and the refusals under faults |
| Can text from the browser become another argument of a command? | No. An action gets a fixed list of values, and options are made from fixed names. | `--tls-ca`, `-x`, commas, blanks and quotes in every text field, name and list |
| Line breaks and control characters? | No line break or NUL gets through in a name or a one-line text. See U-2 and L-6 for the rest. | The same runs, with NUL, tab, ESC, U+0085, U+2028, RLO and zero-width space |
| Is a filter of the journal more than data? | No | Text like SQL in each filter finds nothing |
| Can the web set a barred setting? | No. The daemon refuses it whatever the page sends. | Each with its right mark, also in other spellings |
| Can a stored password go elsewhere? | No. Another address, port, login, TLS mode or TLS name of a peer without its password is refused with `422`; `mail.server` and `mail.username` are barred. | One request for each |
| Can a session make itself permanent? | Not as an admin: there is no call for admin accounts, and `admin.*` is refused from the web. See L-3. | `TestEachCallIsGuarded` |
| Can it run a program or read a file? | No. `controls.gpg`, the settings that name files and `--tls-ca` are barred. | As above; `tls_ca` in the body is refused as unknown |
| Can it fill the disk with buffers? | Not below `disk.min-free`. Two buffers of 4 EiB each do not overflow the sum. | Requests; `storage sync` refuses too |

**Not checked:** the libraries, the build, a proxy in front of gonn, and load by many sessions at once. The scripts are not in the repository.
