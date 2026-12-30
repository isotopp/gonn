# gonn operators handbook

This handbook explains how to set up, connect, and look after a gonn news site. It is written for the person who runs the site: the operator.

Chapters 1 to 8 take you in order from nothing to a site that exchanges articles with a peer. For a site in a container, read chapter 18 in place of chapter 3. Add chapter 10 if people will read and post there. Read chapters 11, 13 and 15 before you rely on the site, and chapter 19 before you let gonn drop spam. The others can wait until you need them.

## Chapters

**Getting started**

1. [Concepts](01-concepts.md): what gonn is, its services, and how an article moves through a site.
2. [Planning a site](02-planning.md): role, names, ports, hardware, and policies to decide first.
3. [Installing a server](03-installing.md): building, the daemon user, the site directory, and running under systemd.
4. [TLS certificates](04-tls.md): the self-signed default, public certificates, and rotation.
5. [Configuration](05-configuration.md): where settings live, changing them live or by hand, what needs a restart, and a reverse proxy.

**Running a site**

6. [Setting up storage](06-storage.md): sizing buffers, storage rules, replacing buffers, and durability.
7. [Newsgroups and control messages](07-groups.md): the catalogue, moderated groups, signed control messages and their keys, the review of the others, and group patterns.
8. [Adding peers](08-peers.md): inbound and outbound agreements, testing, pausing, purging, and removing a peer.
9. [Subscriptions and unsubscriptions](09-subscriptions.md): what you send downstream peers, self-service for peers, and what upstreams send you.
10. [Reader accounts](10-readers.md): reader mode and `MODE READER`, accounts and group access, the web interface for readers and its sessions, posting and post limits, moderated groups, cancels, and abuse.

**Looking after a site**

11. [Monitoring](11-monitoring.md): `gonn stats`, Prometheus, alerts, external checks, and logs.
12. [Maintenance jobs](12-maintenance.md): expiry, a schedule of routine checks, and a daily report timer.
13. [Backup and recovery](13-backup-and-recovery.md): what to back up, crash recovery, restoring, and moving a site.
14. [Performance tuning](14-performance.md): where time goes, measuring hardware, and the runtime settings.
15. [Security](15-security.md): who can reach what, file permissions, network exposure, credentials, and what the operator can see of readers.
16. [Upgrading](16-upgrading.md): replacing the binary, what changes on start, and going back.
17. [Troubleshooting](17-troubleshooting.md): symptoms, how to confirm the cause, and fixes.
18. [Running in a container](18-containers.md): a site in Podman without root, from an empty disk to a service that starts at boot; it replaces chapter 3.
19. [The spam filter](19-spam-filter.md): reading its reports, rules of your own, dropping spam, and finding what was dropped by mistake.
20. [The admin interface](20-admin-interface.md): the web pages for operators: switching them on, accounts, who may reach them, reading the charts, the journal of changes, and what to do after a break-in.

## Other documentation

- [Glossary](../reference/glossary.md) of the terms this handbook uses.
- [Documentation index](../README.md): the handouts to give other people, the reference pages, the examples, and what gonn does not have.

## Conventions

The examples assume:

| Item | Example value |
|---|---|
| Site directory | `/var/lib/gonn` |
| Daemon user and group | `gonn` |
| Executable | `/usr/local/bin/gonn` |
| This site's Netnews name | `news.example.net` |
| An upstream peer | `upstream.example.org` |
| A downstream peer | `downstream.example.com` |

Replace them with your own. Run every `gonn` command as the daemon user unless the text says otherwise. Commands in code blocks can be pasted as they are.
