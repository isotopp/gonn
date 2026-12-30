# 0001 · The admin interface is at `/admin/`, with accounts of its own

Status: decided by the operator on 2026-12-30: the normal web port, a login, admin users managed like readers but with commands of their own, and two kinds of access.

## Context

gonn has one HTTPS listener, for the peers' app, the newsreader, the handbooks and `/metrics`. So far, only somebody with a shell on the server can administer the site.

## Decision

1. **The app is at `/admin/` on the present listener**, and its calls are below `/admin/api/`. `web.admin` switches it on, like `web.readers`, and is off by default. While it is off, every path below `/admin/` answers `404`. The welcome page links to it, as to the other apps that are on.
2. **Admin accounts are separate**, in `admins.yaml`, and are managed with `gonn admin`, which has the operations of `gonn reader`. A reader or peer login never works there, whatever its name.
3. **An account has full access, which is the default, or is read-only.** Read-only means statistics: the overview and the metrics, and nothing else. It sees no journal, account, message or article, and changes nothing.
4. **Each call says which access it needs, and full is the default.** gonn checks it, not the page.
5. **Sessions are in memory only.** They end after an hour without use, after 12 hours in any case, when the account gets another password, is disabled or removed, and when gonn restarts.
6. **Logins go through the same gate as those of peers and web readers** (`internal/weblogin`), with its waits, lockouts and places for password checks.

## Consequences

- No new port, certificate, proxy rule or firewall rule. The login page can be reached by whoever reaches the newsreader. A proxy can limit `/admin/` to some addresses, and the handbook shows how.
- **The admin app shares its origin with the newsreader, which shows strangers' text.** A script that got into the newsreader could use the session of an admin who is logged in with the same browser. The path of a cookie does not prevent that. What prevents it is that no such script runs: the content security policy, text never shown as HTML, and attachments that a browser does not run. The security review of stage 1 checks this for everything that the listener serves.
- Requests from another site, or from another port of the same host, are refused, as in the reader interface.

## Not chosen

- **A listener of its own:** another origin and a port that can stay closed, but one more thing to set up. The operator prefers the normal port.
- **Reader accounts with an admin flag:** a password stored in newsreaders would open the whole site.
- **Sessions in a database:** they would survive a restart, which matters little for a few people.
