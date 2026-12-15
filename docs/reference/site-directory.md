# Site directory reference

Everything a gonn site needs is in one directory, given to every command with `--site` or `GONN_SITE`. Paths below are relative to it. The locations under `paths` in `site.yaml` can be moved; the defaults are shown.

```text
/var/lib/gonn/                       0700  daemon user
├── site.yaml                        0600  site settings
├── groups.yaml                      0600  carried groups
├── readers.yaml                     0600  reader accounts (verifiers)
├── motd.txt                         0600  message of the day, once set
├── storage.yaml                     0600  buffers, metabufs, and rules, once storage has changed
├── storage-proposed.yaml            0600  staged storage changes
├── tls/                             0700
│   ├── cert.pem                     0644  certificate chain
│   └── key.pem                      0600  private key
├── storage/                         0700  paths.storage
│   ├── default.cycbuff              0600  article storage, one file per buffer
│   ├── metadata.sqlite              0600  history, numbering, overview, ownership, pending controls
│   ├── metadata.sqlite-wal          0600  SQLite write-ahead log
│   └── metadata.sqlite-shm          0600  SQLite shared memory
├── peers/                           0700  paths.peers
│   └── <peer>/                      0700  one per peer
│       ├── identity.yaml            0600
│       ├── allowed.yaml             0600
│       ├── requested.yaml           0600
│       ├── effective.yaml           0600
│       └── outbound.sqlite          0600  queue, created on first use
├── run/                             0700  directory of paths.control-socket
│   ├── control.sock                 0600  control socket
│   └── control.sock.lock            0600
├── .control-address                 0600  where the control socket is
└── .serve.lock                      0600  held while gonn serve runs
```

## Files

| File | Created by | Written by | Edit by hand? |
|---|---|---|---|
| `site.yaml` | `init` | `config set` | Yes, then `reload`. Comments survive the next save. See [`site.yaml` reference](site-yaml.md). |
| `groups.yaml` | First `group` change | `group`, `group control approve`, and the daemon when it moves a `pending:` list out | Yes, then `reload`. Each entry under `groups:` has `name`, `moderated`, for a moderated group an optional `submission: plain` ([submission form](cli.md#submission-form); without it, submissions are wrapped), and an optional `description` ([rules](cli.md#group-descriptions)). gonn refuses the file, at start and on `reload`, if a description breaks the rules, a form is unknown, or an unmoderated group has one. A `pending:` list, which older versions kept here, moves to `metadata.sqlite` on start and on `reload`. |
| `readers.yaml` | First `reader add` | `reader` commands | Possible, but use the commands; verifiers must be Argon2id. `moderates` holds the patterns of the moderated groups an account may approve posts for, in the syntax of `groups`; absent means none. |
| `motd.txt` | `motd set` | `motd set`; `motd clear` removes it | Yes, then `reload`. See [the message of the day](#the-message-of-the-day). |
| `storage.yaml` | First `storage sync`, `retire`, or `remove` | Storage commands | Rules only, then `reload`. See [`storage.yaml` reference](storage-yaml.md). Until it exists, gonn uses one `default` buffer and a `*` rule. |
| `storage-proposed.yaml` | First staged storage change | Storage commands | No. |
| `tls/cert.pem`, `tls/key.pem` | `init`, unless `--tls-cert` and `--tls-key` point elsewhere | You or your ACME hook | Replace, then `reload`. |
| `storage/*.cycbuff` | `init` (`default`), `storage sync` | The daemon | Never. |
| `storage/metadata.sqlite*` | First `serve` | The daemon | Never. Back up with `sqlite3 .backup` (chapter 13). |
| `peers/<peer>/*` | `peer inbound set`, `peer outbound set` | Peer commands, the management API | See the [peer files reference](peer-files.md). |
| `peers/.removed/<peer>-<UTC time>/` | `peer remove` | | Removed peers' identity and subscription files, without their queue. Move one back to `peers/<peer>/` and reload to restore the peer. Delete them by hand when sure. |
| `run/control.sock` | `serve` | | No. |
| `.control-address`, `.serve.lock` | `serve` | | No. `.control-address` is removed on a clean stop. |

gonn writes every YAML file with two-space indentation and keeps the comments and key order of the files an operator edits (every file here, and the peer files except `effective.yaml`); see the handbook chapter on [configuration](../handbook/05-configuration.md). It saves a file by writing and syncing a temporary `.<name>.tmp-*` file in the same directory, renaming it, and syncing the directory, so readers never see half a file and a power loss does not bring the old file back. New buffers are created as `.<name>.cycbuff.pending` and linked into place by `storage sync`. A leftover temporary file after a crash is harmless; delete it while gonn is stopped.

## The message of the day

`motd.txt` holds the message readers get from `LIST MOTD` (RFC 6048 §2.5), as plain text with lines ending in LF; `LIST MOTD` sends them with CRLF and dot-stuffed. gonn reads it at start and on `reload`. Without the file there is no message and `LIST MOTD` answers `503`; an empty file is an empty message. The file must be:

- UTF-8;
- without control characters other than TAB and line ends (a CRLF counts as one line end; a lone CR, NUL, ESC, DEL and the C1 controls are refused);
- at most 64 KiB (65,536 bytes).

A file that breaks a rule fails the start, or the `reload`, which then changes nothing and keeps the running message; the error names the file, the line and the reason. `motd set` writes the file with LF line ends and a final line end.

## Ownership and modes

Everything belongs to the daemon user. gonn creates directories `0700` and files `0600`, and refuses to use some of them otherwise:

| Path | Requirement |
|---|---|
| Directory of the control socket | Owned by the daemon user, mode without group or other bits, or `serve` refuses to start |
| `peers/<peer>/` | Private, or peer commands refuse to write |
| `peers/<peer>/identity.yaml` | Private regular file, or it is not loaded |
| `readers.yaml` | Private regular file, or it is not loaded |

The certificate from `init` is world-readable (`0644`); it is public anyway. If you point `tls.certificate` and `tls.key` outside the site directory, the daemon user only needs to read them.

## Size

| Item | Size |
|---|---|
| Each buffer | Its configured capacity, allocated up front |
| `metadata.sqlite` | Grows with the articles in history and their groups; watch it |
| `outbound.sqlite` | Grows with the queue; shrinks back only as SQLite reuses pages |
| Everything else | Kilobytes |

## See also

- [Backup and recovery](../handbook/13-backup-and-recovery.md)
- [Security](../handbook/15-security.md)
- [Peer files reference](peer-files.md)
