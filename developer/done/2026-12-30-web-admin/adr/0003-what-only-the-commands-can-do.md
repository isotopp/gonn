# 0003 · What only the commands can do

Status: accepted, 2026-12-30, with the [stories](../user-stories.md), which the operator approved in advance.

## Context

Who takes over an admin session, through a stolen password or an open browser, can do what the web offers. With all commands on offer, that would include running programs on the server, reading its files, and locking the operator out.

## Decision

**A session in the browser can damage the news site, but gets no further, and cannot keep the operator out.** So the web does not offer:

| Not in the web | Reason |
|---|---|
| Admin accounts | It could lock the operator out, or make an account to come back with |
| Settings that name a file or a program: `controls.gpg`, `tls.*`, `paths.*`, `metrics.token-file`, `mail.password-file`, `mail.ca-file`, and `--tls-ca` of a peer | They make the daemon run a program or read a file |
| `mail.server` and `mail.username` | gonn sends the mail password there |
| `mail.from` | gonn's mail account could send mail in the name of others |
| `web.trusted-proxies` | Whoever is trusted there can lock others out of the login, or avoid the lockout |
| A new address, port, TLS mode or TLS name of a peer that we feed, without its password | gonn would send the stored password to the new address |
| Showing any stored password | None is ever sent to the browser, only whether there is one |

The web shows these settings, except secrets, and names the command that changes them.

## Consequences

- The list is a mark in the settings table (`internal/site`). A new setting must say on which side it is, or a test fails.
- After a break-in, `gonn admin disable` ends all sessions of the account at once, and `gonn admin log` shows what was done.
