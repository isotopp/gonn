# gonn operators handbook

This handbook explains how to set up, connect, and look after a gonn news site. It is written for the person who runs the site: the operator.

Read chapters 1 to 5 in order before you put a site into service. The later chapters each cover one area and can be read when you need them.

## Chapters

**Getting started**

1. [Concepts](01-concepts.md): what gonn is, its services, and how an article moves through a site.
2. [Planning a site](02-planning.md): role, names, ports, hardware, and policies to decide first.
3. [Installing a server](03-installing.md): building, the daemon user, the site directory, and running under systemd.
4. [TLS certificates](04-tls.md): the self-signed default, public certificates, and rotation.
5. [Configuration](05-configuration.md): where settings live, changing them live or by hand, and what needs a restart.

**Running a site**

6. [Setting up storage](06-storage.md): sizing buffers, storage rules, replacing buffers, and durability.
7. [Newsgroups and control messages](07-groups.md): the catalogue, moderated groups, `newgroup` and `rmgroup` review, and group patterns.
8. [Adding peers](08-peers.md): inbound and outbound agreements, testing, pausing, purging, and removing a peer.
9. [Subscriptions and unsubscriptions](09-subscriptions.md): what you send downstream peers, self-service for peers, and what upstreams send you.
10. [Reader accounts](10-readers.md): the reader service, accounts and group access, posting and post limits, moderated groups, cancels, and abuse.

**Looking after a site**

11. [Monitoring](11-monitoring.md): `gonn stats`, Prometheus, alerts, external checks, and logs.
12. [Maintenance jobs](12-maintenance.md): expiry, a schedule of routine checks, and a daily report timer.
13. [Backup and recovery](13-backup-and-recovery.md): what to back up, crash recovery, restoring, and moving a site.
14. [Performance tuning](14-performance.md): where time goes, measuring hardware, and the runtime settings.
15. [Security](15-security.md): who can reach what, file permissions, network exposure, and credentials.
16. [Upgrading](16-upgrading.md): replacing the binary, what changes on start, and going back.
17. [Troubleshooting](17-troubleshooting.md): symptoms, how to confirm the cause, and fixes.

## Other documentation

- [Glossary](../reference/glossary.md) of the terms this handbook uses.
- **Handouts** to give other people, with placeholders to fill in:
  - for peer administrators: [peering request](../handouts/peers/peering-request.md), [feed subscription](../handouts/peers/feed-subscription.md), [ending a peering](../handouts/peers/depeering.md);
  - for readers: [getting started](../handouts/readers/getting-started.md), [posting](../handouts/readers/posting.md), [cancel and supersede](../handouts/readers/cancel-and-supersede.md);
  - for moderators: [approving posts](../handouts/moderators/approving.md).
- **Reference**: [commands](../reference/cli.md), [`site.yaml`](../reference/site-yaml.md), [`storage.yaml`](../reference/storage-yaml.md), [peer files](../reference/peer-files.md), [site directory](../reference/site-directory.md), [environment variables](../reference/environment.md), [metrics](../reference/metrics.md), [management API](../reference/management-api.md), [NNTP responses](../reference/nntp-responses.md).
- **Examples**: [systemd](../examples/systemd/), [TLS hooks](../examples/tls/), [Prometheus](../examples/prometheus/).
- [The documentation plan](../README.md), with the list of known gaps.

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
