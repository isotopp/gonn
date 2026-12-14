# 15. Security

This chapter describes who can reach what on a gonn site, with which credential, and how to keep each door narrow.

## Who can do what

| Entry point | Who | Credential | Can do |
|---|---|---|---|
| Control socket `run/control.sock` | Local users who can open it | File permissions | Everything: configuration, accounts, peers, storage, expiry |
| Transit listener | Peers | Inbound username and password (per peer) | Offer articles. Nothing else. |
| Reader listener | Readers | Reader username and password | Read allowed groups; post to allowed, unmoderated groups; cancel own posts |
| Management HTTPS | Peers' staff | Inbound login or dedicated management login | Read the peer's subscription; change its request |
| Management HTTPS `/metrics` | Prometheus | Bearer token from `metrics.token-file` | Read counters |
| Metrics HTTP | Anyone who can reach it | None | Read counters |
| Outbound connections | gonn, to peers | Outbound password per peer, stored in plain text | Offer articles to the peer |

Every network service except metrics HTTP requires TLS 1.2 or later, and every NNTP command except `CAPABILITIES`, `STARTTLS`, and `QUIT` requires TLS. Every command that reads, offers, or posts an article also requires a login. Credentials do not cross services: a peer login does not work for reading, a reader login does not work for transit or management.

## The control socket

Anyone who can connect to the control socket controls the site. gonn has no other check: it relies on file permissions.

- The socket's directory must be owned by the daemon user and closed to everyone else (`0700`), or gonn refuses to start: `control socket directory ... must be private and owned by the daemon user`.
- The socket itself is `0600`.
- Root can always connect.

Run administrative commands as the daemon user (`runuser -u gonn -- gonn ...`, chapter 3). Do not add people to the `gonn` group to give them access; the directory is closed to the group anyway. Give administrators `sudo` rights to run `gonn` as the daemon user instead, and log those.

If you move the socket with `paths.control-socket`, the same rules apply to its directory.

## Files and permissions

gonn creates everything in the site directory private to the daemon user (directories `0700`, files `0600`) and checks some of it:

| File | Holds | gonn checks |
|---|---|---|
| `peers/<peer>/identity.yaml` | Inbound verifier; **outbound password in plain text** | Refuses to load it unless it is a regular file closed to group and others |
| `peers/<peer>/` | Peer files and queue | Refuses to write to it unless it is private |
| `readers.yaml` | Reader verifiers | Refuses to load it unless private |
| `tls.key` | TLS private key | Refuses to start or reload unless it is a regular file closed to group and others |
| Metrics token file | Bearer token | Refuses to start or reload unless it is a regular file closed to group and others; answers `503` if it becomes readable |

Keep the site directory `0700` and owned by the daemon user. If the TLS key lives outside the site directory, as with the hooks in chapter 4, it must still be owned by the daemon user with mode `0600`.

Passwords for peers' inbound logins, management logins, and readers are stored as Argon2id verifiers. Outbound peer passwords must be usable, so they are stored as given. Treat backups as secret (chapter 13).

## Network exposure

- **Transit**: open to your peers' addresses only, if you can. Firewall rules by peer address add a layer the login alone does not.
- **Reader**: open to your readers. If they are on known networks, restrict it to those.
- **Management HTTPS**: open to peers who manage their subscriptions, and to Prometheus if it uses the token endpoint. Nothing else is served there except the subscription app and `/metrics`.
- **Metrics HTTP**: loopback or a private network only. It has no authentication and reveals peer names and traffic volumes.

Limits that slow down password guessing:

- NNTP: a session must log in within 20 seconds; three failed logins close it; at most four password checks run at once per service, and further logins get `400 Authentication temporarily unavailable`.
- Management: at most four password checks at once; more get `503`.
- Each password check takes deliberate CPU time (Argon2id, 64 MiB).

gonn does not log failed logins and has no lockout or address blocking. **(gap.)** If you see guessing, block addresses in the firewall.

## Credentials

Give every peer and every person their own login. Rotate them (chapter 12):

| Credential | Rotate with | Takes effect |
|---|---|---|
| Inbound peer password | `gonn peer inbound set` | At once; open sessions continue |
| Outbound peer password | `gonn peer outbound set` | Next connection |
| Management login | `gonn peer user rotate` | At once, including requests in progress |
| Reader password | `gonn user rotate` | At once; open sessions end at their next command |
| Metrics token | Replace the file | Next scrape |
| TLS certificate | Replace the files, `gonn reload` | New connections |

Pass passwords with `--password-file` from a file that you then delete, or from a password manager on standard input. Do not put them on the command line, where other users can see them in the process list.

## Outbound TLS

gonn verifies every peer's certificate before it sends a password, against the system's CAs or the peer's `--tls-ca` file, and the name in the address or `--tls-name`. There is no way to turn verification off. For a peer with a self-signed certificate, put that certificate in its `--tls-ca` file.

## The systemd unit

[`examples/systemd/gonn.service`](../examples/systemd/gonn.service) runs gonn as the `gonn` user with only `CAP_NET_BIND_SERVICE`, a read-only system except the site directory, private `/tmp`, no new privileges, and a system-call filter. Keep those settings; add `ReadWritePaths` for any other path gonn must write.

## Cancels and withdrawals

Anyone can send a cancel message. gonn decides whether to honour one as INN does with `docancels auth`:

- An incoming cancel or `Supersedes` withdraws the target only if the target has no `Cancel-Lock`, or the request carries a matching `Cancel-Key` (RFC 8315, SHA-256 or SHA-512).
- If the target is not on the site, the request is discarded; a later arrival of the target is accepted as usual.
- Every local post carries a site lock tied to the reader's account, so only that account can withdraw it, through gonn (chapter 10).
- Cancel messages are relayed to peers like any other article, so peers make their own decision.

## Control messages

`newgroup` and `rmgroup` never change the catalogue by themselves; they wait for your review (chapter 7). **(gap: gonn does not check PGP signatures on control messages.)** Verify the sender by other means before approving.

## Checklist

- [ ] Site directory `0700`, owned by the daemon user; nobody else in its group needs access
- [ ] Administrators run `gonn` through `sudo -u gonn` or `runuser`
- [ ] Metrics HTTP on loopback or a private address
- [ ] Firewall: transit limited to peers where possible
- [ ] Every peer and person has an own login
- [ ] Backups encrypted
- [ ] systemd hardening kept

## See also

- [Installing a server](03-installing.md)
- [TLS certificates](04-tls.md)
- [Backup and recovery](13-backup-and-recovery.md)
- [Site directory reference](../reference/site-directory.md)
