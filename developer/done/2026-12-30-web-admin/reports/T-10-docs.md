# T-10: The documentation

Built on `6de3f4d5`, in the branch `web-admin/t-10`. This is the documentation only. The security review and the load tests of T-10 have reports of their own.

## What was written

- **A new chapter, [19. The admin interface](../../../../docs/handbook/20-admin-interface.md):** switching it on, accounts and access, limiting `/admin/` to some addresses, sessions, how to read each page, the journal, what to do after a break-in, and why programs use the commands. It is the last chapter, so no number or file name of another one changed. Later stages can add their pages below "Read the pages", and have to change the sentences that say that the pages change nothing (at the top, in "After a break-in", and in the table of chapter 15).
- **Other chapters:** configuration, monitoring, maintenance, backup, security, upgrading, troubleshooting and containers each got their part. Chapter 15 now has a section on the journal of changes, and the interface in its tables.
- **References:** see "Mended" below. `metrics.md`, `json-output.md` and `log-messages.md` needed no change.
- **Examples:** `apache.conf` has lines that limit `/admin`, commented out. The Quadlet file names the switches of the apps.
- **`AGENTS.md`:** the calls below `/admin/api/` are private to the app.

## Mended

- `site-yaml.md` called the newsreader a placeholder.
- `site-directory.md` said that gonn closes the history of metrics when `web.peers` is switched off. It goes on while `web.admin` is on.
- Chapter 11: the example of `gonn stats` lacked `storage free bytes`.
- Chapter 5: the list of what `gonn reload` reads lacked `control-keys.yaml`, `control-keys.gpg` and `admins.yaml`.
- Chapter 13: the command for the configuration backup did not take `admins.yaml`.
- Chapter 16: the example of the refused database had schema version 17.

The handouts and `docs/peer` were searched for statements about the web and statistics. Nothing was wrong.

## What was checked, and how

Against a real daemon, built from this branch, in a temporary site with three peers and about 5 articles a second:

| What | Result |
|---|---|
| `web.admin` off and on | `404`, then `307` to `/admin/v1/` |
| All `gonn admin` commands, and `gonn admin log` with its filters | As documented; the output in the chapter is from there |
| What ends a session | Disable, rotate, `web.admin` off and a restart of gonn end it. Another access does not. The limits of 1 and 12 hours and of 20 sessions were read in the code only |
| A read-only account at the journal | `403` `read_only` |
| Upgrade from v0.7.0, and back | Schema 17 to 18; the old program refuses the database, and `admin` below `web` once gonn has saved `site.yaml` |
| Pages of the app in headless Chrome | Overview, feed, peers, one peer, storage, readers, searches and journal opened; the texts that the chapter quotes from them agree, or were read in the source |
| The chapter at `/handbooks/`, at 1000 and 375 px | No page wider than the window; long lines of code scroll in their box |

**The Apache example, with its lines switched on:** an allowed and another address, at `/`, `/handbooks/`, `/peers/v1/` and `/admin/` with its calls. The other address got `403` for `/admin`, `/admin/v1/`, `/admin/api/session`, and for the spellings `/%61dmin/`, `//admin/v1/` and `/x/../admin/v1/`. A login through the proxy worked from the allowed address.

This ran in the Apache 2.4.67 of macOS and **not in a container**: the Podman machine was stopped, and it is shared, so it was not started. The two addresses were `127.0.0.1` and `::1`, so networks such as `192.0.2.0/24` were not tried. `mod_remoteip` was not tried either.

## Not covered

- The fail2ban filter was read against the log lines, but fail2ban did not run.
- The Quadlet file got comments only, and no container was started.
- The `ssh` tunnel and the `journalctl` lines were not run.
- Warnings that need hours of past were not seen. Their limits are from the code.

## Found, and not changed

- **Hand edits can be lost.** The task said that commands refuse to save over files that are not loaded or are damaged. In this branch that is so only for a file that does not parse. A valid edit of `admins.yaml` without `gonn reload` is overwritten without a word. The refusal is in the branch of stage 2, with its own documentation. The chapter describes what this branch does, and has to change when that branch is merged ("Who gets in").
- **gonn takes admin passwords of any length.** One of five characters was accepted. The chapter recommends a long one.
- **gonn does not log successful logins of admins.** After a break-in, only the log of a proxy tells when and from where.
- **Read-only accounts get all of `gonn stats`,** which includes the addresses of peers without a login and the errors of stores. This is for the security review to judge.

## For the changelog

What an operator must do when upgrading:

- Back up `metadata.sqlite` first. It gets schema version 18, which an older gonn refuses. An older gonn also refuses `web.admin` in `site.yaml`, which is there after the first setting that is saved.
- Replace the fail2ban filter, so that it knows `service=admin`.
- Add `admins.yaml` to the backup, if it names files one by one.
- Have up to 50 MB to spare in the storage directory if `web.enabled` is on: the history of metrics begins by itself, also without the admin interface.

What is new:

- The admin interface at `/admin/`, off by default (`web.admin`), with accounts from `gonn admin`.
- The journal of changes, `gonn admin log`, and the log line `site changed`.
- Peers see the statistics of their feed and some sums of the site. Only `web.peers` off prevents that.
- `gonn_storage_free_bytes`, and `storage free bytes` in `gonn stats`.
- The welcome page is in two parts.
- Handbook chapter 20, and lines in the Apache example that limit `/admin`.
