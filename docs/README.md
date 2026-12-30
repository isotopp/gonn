# gonn documentation

gonn is a Usenet news server. These pages are for the people who run a gonn site. Administrators of other sites who get news from one have a [handbook for peers](peer/README.md) of their own, and readers the [handbook for readers](reader/README.md). Every gonn site also serves all three as web pages, without a login: these at `/handbooks/operator/`, the others at `/handbooks/peer/` and `/handbooks/reader/`. The [top-level README](../README.md) has a quick start. Notes for people who work on gonn itself are in [`developer/`](../developer/).

| Part | For | What it is |
|---|---|---|
| [Handbook](handbook/README.md) | The operator of a site | How to set up, connect and look after a site: why, and in what order |
| [Handbook for peers](peer/README.md) | The administrators of the sites you feed | How to choose the groups they get, in the app or with a program |
| [Handbook for readers](reader/README.md) | The people with a reader account | What news is, how to read and write it with a program or in the browser, and what a post shows |
| [Handouts](#handouts) | Peers, readers and moderators | Short documents the operator fills in and sends |
| [Reference](#reference) | Anyone who looks up a detail | Every command, setting, file, metric, log message and reply |
| [Examples](#examples) | The operator | Files to copy: systemd, Podman, TLS renewal, a reverse proxy, INN, Prometheus |

## Where to start

| You want to | Read |
|---|---|
| Try gonn on one machine | The [quick start](../README.md#quick-start), then [Concepts](handbook/01-concepts.md) |
| Set up a site that exchanges news | Handbook chapters [1](handbook/01-concepts.md) to [8](handbook/08-peers.md), in order |
| Run the site in a container | [Running in a container](handbook/18-containers.md) |
| Add or remove a peer | [Adding peers](handbook/08-peers.md), step by step for a gonn or INN peer; with INN, [Peering with INN](handbook/08-peers.md#peering-with-inn), or without TLS as a [legacy peer](handbook/08-peers.md#legacy-peers) |
| Change which groups flow | [Newsgroups](handbook/07-groups.md) for what you carry, [Subscriptions](handbook/09-subscriptions.md) for what a peer gets |
| Give people accounts | [Reader accounts](handbook/10-readers.md) |
| Offer the web interface for readers | [The web interface](handbook/10-readers.md#the-web-interface-for-readers), and [a reverse proxy](handbook/05-configuration.md#behind-a-reverse-proxy) before it |
| Carry moderated groups | [Set up moderated groups](handbook/10-readers.md#set-up-moderated-groups) |
| Keep articles longer, or replace a buffer | [Setting up storage](handbook/06-storage.md) |
| Keep spam out | [The spam filter](handbook/19-spam-filter.md) |
| Know that the site is well | [Monitoring](handbook/11-monitoring.md) and [Maintenance jobs](handbook/12-maintenance.md) |
| Run the site in the browser: see how it does, decide what waits, change groups, readers and peers | [The admin interface](handbook/20-admin-interface.md) |
| Prepare for the loss of a disk, or recover from it | [Backup and recovery](handbook/13-backup-and-recovery.md) |
| Find out why something does not work | [Troubleshooting](handbook/17-troubleshooting.md) |
| Look up a word | [Glossary](reference/glossary.md) |

## Handouts

Each starts with a note to the operator. Fill in the values in angle brackets before you send it, and send passwords separately. How peers choose their groups is in the [handbook for peers](peer/README.md), to which their handout leads.

| Send to | Handout |
|---|---|
| A peer's administrator | [Peering request](handouts/peers/peering-request.md), [Peering from INN](handouts/peers/inn-peer.md), [the same without TLS](handouts/peers/inn-legacy-peer.md), [Your news feed](handouts/peers/feed-subscription.md), [Ending a peering](handouts/peers/depeering.md) |
| A reader | [Getting started](handouts/readers/getting-started.md), which leads to the [handbook for readers](reader/README.md) |
| A moderator | [Approving posts](handouts/moderators/approving.md) |

## Reference

| Page | Lists |
|---|---|
| [Commands](reference/cli.md) | Every `gonn` command and flag, exit codes |
| [JSON output](reference/json-output.md) | The fields that commands print with `--output json` |
| [`checkgroups` messages](reference/checkgroups.md) | How gonn reads and lists them, and which of two is the newer one |
| [`site.yaml`](reference/site-yaml.md) | Every site setting, its default, and how a change takes effect |
| [Environment variables](reference/environment.md) | The variable for each setting, and the runtime settings in detail |
| [`storage.yaml`](reference/storage-yaml.md) | Buffers, metabufs and storage rules |
| [Peer files](reference/peer-files.md) | The files of each peer |
| [Site directory](reference/site-directory.md) | What lives where, with owners and modes; the formats of `nnrp/motd.txt` and `nnrp/moderators` |
| [Metrics](reference/metrics.md) | The lines of `gonn stats`, the Prometheus series, the admission state |
| [Log messages](reference/log-messages.md) | Every message in the log, what it means and what to do |
| [NNTP responses](reference/nntp-responses.md) | The replies gonn sends and why, and the differences from INN |
| [Management API](reference/management-api.md) | All paths of the HTTPS listener, and the interface for peers |
| [Reader API](reference/reader-api.md) | The HTTPS calls for readers, which the web newsreader uses |
| [Glossary](reference/glossary.md) | The terms these pages use |

## Examples

| Directory | Holds |
|---|---|
| [`examples/systemd/`](examples/systemd/) | The unit for the daemon, and a daily report with its timer |
| [`examples/quadlet/`](examples/quadlet/) | The unit for a container in Podman ([chapter 18](handbook/18-containers.md)) |
| [`examples/tls/`](examples/tls/) | Hooks that install a renewed certificate, for certbot and Apache `mod_md` |
| [`examples/proxy/`](examples/proxy/) | A virtual host for Apache as a reverse proxy before the web listener |
| [`examples/inn/`](examples/inn/) | The entries for an INN that exchanges a feed without TLS with gonn ([chapter 8](handbook/08-peers.md#legacy-peers)) |
| [`examples/prometheus/`](examples/prometheus/) | Scrape configuration, alert rules with their tests, and a blackbox probe |

## What gonn does not have

The handbook says what to do instead. What is planned is in [`developer/future-work.md`](../developer/future-work.md).

- Commands to list or end single web sessions of [readers](handbook/10-readers.md#web-sessions) or [admins](handbook/20-admin-interface.md#sessions).
- A second factor for the login of an admin ([chapter 20](handbook/20-admin-interface.md#before-you-switch-it-on) says what to do instead).
- A list of addresses that may open the admin interface: let a [reverse proxy](handbook/20-admin-interface.md#limit-it-to-some-addresses) do that.
- A check that an `Approved` header is genuine ([chapter 15](handbook/15-security.md#moderated-groups)).
- Client certificates for peers ([chapter 15](handbook/15-security.md#network-exposure)).
- A command to create many reader accounts ([chapter 10](handbook/10-readers.md#many-accounts-at-once) has a shell loop).
- A command for the operator to cancel a reader's post ([chapter 10](handbook/10-readers.md#handling-abuse)).
- A command that puts a wrongly dropped article back into its groups ([chapter 19](handbook/19-spam-filter.md#when-a-good-article-was-dropped)).
- NoCeM, and a search for texts that are similar but not equal ([chapter 19](handbook/19-spam-filter.md#what-it-does-not-find)).
- A tool for moderators. They read mail, and post with their own software or the small program in the [handout](handouts/moderators/approving.md#posting-the-approved-article).
- A load test on a disk of your choice: it always creates its site under `/tmp` ([chapter 14](handbook/14-performance.md#measuring-your-hardware)).
- A Grafana dashboard ([chapter 11](handbook/11-monitoring.md#dashboards) suggests a layout).

Not planned, because other means do the job:

- an API for programs that administer a site: they use the [commands](handbook/20-admin-interface.md#programs-use-the-commands);
- a search in the text of articles: searches cover [subject and author](handbook/10-readers.md#searching);
- an index for these searches: gonn reads a compact file from end to end, which is [fast enough](handbook/14-performance.md#the-header-file-for-searches);
- a backup command, or one to recreate an empty buffer ([chapter 13](handbook/13-backup-and-recovery.md));
- an import of `active` files ([chapter 7](handbook/07-groups.md#building-the-catalogue));
- buffers on different filesystems ([chapter 6](handbook/06-storage.md#disk-space));
- a setting for the log level or format ([chapter 11](handbook/11-monitoring.md#logs));
- a list of addresses that restricts peers with a login: use the firewall ([chapter 15](handbook/15-security.md#network-exposure)). Only [legacy peers](handbook/08-peers.md#legacy-peers), which have no login, are known by address.

## Changing these pages

**Everything in `docs/` is public.** Every gonn site serves it to anybody, without a login. Put no passwords, keys, real names, or addresses of your own here, and fill in the handouts in a copy somewhere else. `make check` fails for private keys, password verifiers, and for mail addresses, host names and IP addresses that could be somebody's. It cannot find everything, so read your change with this in mind. In examples, use names such as `news.example.net` and addresses such as `192.0.2.7`.

Change the handbook and the reference in the same commit as the feature. State a fact in one place and link to it. Tests compare `cli.md`, the commands in `json-output.md`, `site-yaml.md`, `environment.md`, `log-messages.md`, the series and lines in `metrics.md`, and the replies and capabilities in `nntp-responses.md` with the code, as part of `make check`, and the [keys of the newsreader](reader/browser/11-keys.md) with the app, as part of `make web-test`; the other pages are checked by hand.

The pages are read on GitHub and on the web, and `make check` fails for what does not work there:

- Links are relative to the file, and lead to a page, a heading or a file that exists.
- Write `<placeholder>` in backquotes, or as `\<placeholder>`. HTML is not shown.
- Each page begins with a heading of level 1, its title in the list of chapters. The list has the order of the file names.
- A new file directly in `docs/`, or a new directory, also needs its name in `docs/embed.go`.

Each handbook has readers of its own, and each page is in one handbook only. `docs/peer/` is the handbook for peers, `docs/reader/` that for readers, and the rest of `docs/` is that of the operators. Links may lead from one to the other. A further handbook needs three things: a directory here, a `go:embed` line for it in `docs/embed.go`, and an entry in `Published` in `internal/handbooks`. `make check` fails for a file that is in no handbook, or in two.

Each Mermaid diagram needs a picture for the web, where it shows without JavaScript. GitHub shows the Mermaid block itself. When you add or change one, `make check` names the SVG file to draw, and the line that ties it to the block. Use no `style` in it, and give it a background of its own. The block's `accDescr:` line is the text for people who cannot see the picture.
