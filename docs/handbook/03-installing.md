# 3. Installing a server

This chapter takes you from source code to a gonn site running under systemd, reachable by peers. It assumes a Linux server. gonn also builds and runs on macOS, which is useful for testing; the systemd parts do not apply there. To run gonn in a container, read [chapter 18](18-containers.md) instead.

You will:

1. build the executable,
2. create the daemon user and site directory,
3. initialize the site,
4. run it under systemd,
5. check it,
6. open the NNTP service to the network.

Before you start, decide your site's Netnews name (its Path identity) and the host name peers will connect to. If you plan to use a public TLS certificate, read [chapter 4](04-tls.md) first: it is easiest to pass the certificate to `gonn init`.

## Requirements

- Linux or macOS. gonn uses platform-specific calls to preallocate and flush article storage and is tested only on these two. For NetBSD, see [below](#netbsd).
- Go 1.27.5 or later, to build; earlier releases lack two fixes in the standard library that gonn needs. The build from a checkout needs no network access: dependencies are vendored.
- Disk space for article storage. A new site creates buffers of 1 GiB, 256 MiB and 64 MiB; a real feed needs far more (chapter 6).
- A host name with forward and reverse DNS, and a TLS certificate for it, if peers or readers connect over the internet.

## Build the executable

From a checkout of the source:

```sh
CGO_ENABLED=0 go build -mod=vendor -o gonn ./cmd/gonn
```

`make build` runs the same command and also stamps the version from the git tags, which `gonn version` prints; a plain `go build` prints `devel`. `make help` lists the other targets, including the tests.

`CGO_ENABLED=0` produces a static executable with no C library dependency, which you can copy to any Linux machine of the same architecture. To build on a Mac for a Linux server, add the target:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -mod=vendor -o gonn ./cmd/gonn
```

Install it as root:

```sh
install -o root -g root -m 0755 gonn /usr/local/bin/gonn
```

The executable contains the web apps of the management service and this handbook, so there are no other files to install.

### Without a checkout

Go can also download the latest release and build it. This needs network access:

```sh
CGO_ENABLED=0 go install github.com/isotopp/gonn/cmd/gonn@latest
```

The executable is then in the directory `bin` below the one that `go env GOPATH` prints, unless you have set `GOBIN`. For a server, install it as root from there, as above. To get a certain release, name it in place of `latest`, such as `@v1.2.3`. Releases up to v0.12.3 cannot be installed this way.

`gonn version` prints the release, and `unknown` for the commit.

### NetBSD

gonn compiles for NetBSD on amd64, but we have no NetBSD machine and have never run it there. Treat it as an experiment, and report what you find as an issue on GitHub. To build on another system, set `GOOS=netbsd GOARCH=amd64`. On other architectures the SQLite library does not compile.

What differs from Linux:

- **Syncs do not flush the drive's write cache.** gonn uses `fsync`, which on NetBSD hands the data to the drive and no more. After a power failure, articles that gonn had already accepted can be missing unless the drive's cache survives it.
- **New buffers are filled with zeroes,** so creating a large one takes as long as writing it.
- The number of open files is missing from the metrics.

## Create the daemon user and site directory

gonn runs as an ordinary user that owns the site directory and nothing else. As root:

```sh
useradd --system --home-dir /var/lib/gonn --shell /usr/sbin/nologin gonn
install -d -o gonn -g gonn -m 0700 /var/lib/gonn
```

The site directory must be private to the daemon user. gonn creates every file in it readable only by that user, and it refuses to start if the control socket's directory is accessible to anyone else.

All data is in one directory, the storage directory (`paths.storage`): buffers, article store, databases and the queues of your peers. By default it is `storage` in the site directory. Then put the site directory on the filesystem that has the space (chapter 6). Or keep only the settings in the site directory, and give `init` another place for the data, as shown below.

## Initialize the site

Run `gonn init` as the daemon user. With no certificate options it creates a self-signed certificate for `localhost`, which is enough to try gonn out on one machine:

```sh
runuser -u gonn -- gonn init --site /var/lib/gonn
```

To use a certificate you already have, pass the chain and key. gonn checks that they load and are currently valid, and records their absolute paths in `site.yaml`:

```sh
runuser -u gonn -- gonn init --site /var/lib/gonn \
    --tls-cert /etc/gonn/tls/cert.pem --tls-key /etc/gonn/tls/key.pem
```

The daemon user must be able to read both files. Chapter 4 shows how to keep them up to date: the hooks there write to `/etc/gonn/tls` as `gonn`, so that directory [must belong to `gonn`](04-tls.md#who-owns-the-directory).

To put the data on another filesystem, name the storage directory. This example has the settings in `/etc/gonn/site`, and a large filesystem mounted at `/var/spool/news`. Both `/etc/gonn` and `/var/spool/news` must exist and belong to `gonn`:

```sh
runuser -u gonn -- gonn init --site /etc/gonn/site --storage /var/spool/news/gonn
```

`init` creates the directory, or uses one that is empty. It refuses if the directory above is missing, because the filesystem is then probably not mounted. The site directory must stay writable for gonn, which saves its settings there. A script of yours that runs as root must not write below `/etc/gonn` then, since the directory is gonn's: let it write as `gonn`, as the [hooks for the certificate](04-tls.md#who-owns-the-directory) do.

`init` creates:

| Path | Contents |
|---|---|
| `site.yaml` | Site settings, all at their defaults; the settings it leaves out appear as commented-out lines with their defaults |
| `tls/cert.pem`, `tls/key.pem` | Self-signed certificate and key, valid for one year (only without `--tls-cert`) |
| `storage/default.cycbuff`, or `default.cycbuff` in the directory from `--storage` | A 1 GiB article buffer, allocated in full |
| `storage/junk.cycbuff`, beside it | A buffer of 256 MiB for [articles for unknown groups](07-groups.md#unknown-groups), allocated in full |
| `storage/spam.cycbuff`, beside it | A buffer of 64 MiB for copies of [what the spam filter dropped](19-spam-filter.md#the-copies-in-spam), allocated in full |
| `storage.yaml` | The three buffers, and the rule that sends the articles of all your groups to the first |
| `peers/` | Empty; one directory per peer will appear here |
| `control-keys.yaml`, `control-keys.gpg` | The keys that sign control messages: those of the Big 8 and of `de.*`, switched on, and [four more](07-groups.md#the-keys), switched off |
| `nnrp/moderators` | The moderators list of INN's sample: where posts to moderated groups go ([chapter 10](10-readers.md#moderated-groups)) |

`init` refuses to run on a directory that already has a `site.yaml`, so it cannot overwrite a working site.

The new site has two defaults you will change before going live: its Path identity is the placeholder `gonn`, and every listener is on `127.0.0.1`. You can change both once the daemon is running.

## Run in the foreground

To try the site out, run it in a terminal:

```sh
runuser -u gonn -- gonn serve --site /var/lib/gonn
```

gonn logs its runtime settings and then `gonn ready`. It runs until you press Ctrl-C or send it `SIGTERM`, then shuts down cleanly. Only one daemon can serve a site directory at a time; a second `gonn serve` on the same directory exits with a lock error.

For real use, run it under systemd.

## Run under systemd

gonn has no daemon mode of its own. It runs in the foreground, logs to standard error, and stops on `SIGTERM`, which is what systemd expects.

Copy [`docs/examples/systemd/gonn.service`](../examples/systemd/gonn.service) to `/etc/systemd/system/gonn.service`, adjust the paths if yours differ, and start it:

```sh
systemctl daemon-reload
systemctl enable --now gonn
systemctl status gonn
```

What the unit does:

- **Runs as `gonn`**, with the site directory as the only writable path. For a site made with `--storage`, change both `--site` options in the unit, and name both directories: `ReadWritePaths=/etc/gonn/site /var/spool/news/gonn`.
- **Grants `CAP_NET_BIND_SERVICE`**, so gonn can listen on the standard NNTP ports 119 and 563 without root. Remove it if you only use ports above 1023.
- **Maps `systemctl reload gonn` to `gonn reload`**, which re-reads the configuration files and certificate without dropping connections.
- **Waits up to 60 seconds on stop.** A clean shutdown runs a final sync round and records the exact write position in each buffer. A crash or a kill of the process loses no acknowledged article, but gonn then skips a reserved stretch of each buffer, and the oldest articles in it become unavailable (chapter 6).
- **Applies systemd's hardening options.** If you keep TLS files outside `/etc` or the site directory, check that `ProtectSystem` and `ProtectHome` still allow gonn to read them.

Runtime settings such as `concurrency.threads` are read once at start. Set them in `site.yaml`, or as variables such as `GONN_THREADS` with `Environment=` lines in the unit or in a drop-in made with `systemctl edit gonn`, then restart (chapter 5, [Runtime tuning](05-configuration.md#runtime-tuning)).

Read the logs with:

```sh
journalctl -u gonn
```

### In a container

There is an image of gonn for Podman. [Chapter 18](18-containers.md) sets up a site with it, from an empty disk to a container that starts at boot, and takes the place of this chapter.

`make image` builds the image from the source, and `make image-test` runs a site from it as a check. gonn respects the container's CPU limit when choosing how many threads to use.

## Administer the running site

Every administrative command talks to the running daemon through the control socket, `run/control.sock` in the site directory. Run them as the daemon user:

```sh
runuser -u gonn -- gonn stats --site /var/lib/gonn
```

To save typing, define a shell alias for root:

```sh
alias gonn='runuser -u gonn -- /usr/local/bin/gonn --site /var/lib/gonn'
```

Or set the site directory once in the environment; `--site` beats it:

```sh
export GONN_SITE=/var/lib/gonn
alias gonn='runuser -u gonn -- /usr/local/bin/gonn'
```

The rest of this handbook writes commands as `gonn ... --site /var/lib/gonn` and assumes you run them as the daemon user.

If you move the control socket with `paths.control-socket`, its parent directory must exist, belong to the daemon user, and be inaccessible to anyone else.

## Check the site

`gonn stats` confirms the daemon is running and lists its listeners and counters:

```console
$ gonn stats --site /var/lib/gonn
gonn is running
NNTP implicit TLS: 127.0.0.1:1563
NNTP STARTTLS: 127.0.0.1:1119
management HTTPS:
metrics HTTP:
uptime: 2s
admission: running
articles accepted: 0
...
```

An empty address means that service is off. `gonn config show` prints the full active configuration.

## Set the site's name

Set the Path identity to your site's fully qualified Netnews name before you exchange articles with anyone. It goes into the `Path` header of every article you pass on, and peers name your site after it:

```sh
gonn config set --site /var/lib/gonn path-identity news.example.net
```

Choose it once. Peers record it, and changing it later confuses loop detection on other sites.

## Open the NNTP service to the network

The NNTP service listens on loopback until you change it. To accept peers from the network on the standard ports:

```sh
gonn config set --site /var/lib/gonn nntp.implicit-tls '[::]:563'
gonn config set --site /var/lib/gonn nntp.starttls '[::]:119'
```

The change takes effect at once; there is no need to restart. `[::]` listens on all IPv4 and IPv6 addresses on most systems. Use a specific address to listen on one interface only. Set an address to the empty string to turn that mode off:

```sh
gonn config set --site /var/lib/gonn nntp.starttls ''
```

Peers must use the port that matches their TLS mode: implicit TLS on 563, STARTTLS on 119. Readers use the same two ports once you turn on reader mode ([chapter 10](10-readers.md)).

Then allow the ports through the firewall, for example with nftables:

```sh
nft add rule inet filter input tcp dport { 119, 563 } accept
```

While the site has no readers, you may want to restrict these ports to your peers' addresses. gonn requires a login from every peer but a [legacy one](08-peers.md#legacy-peers), and a firewall also keeps out connection floods.

Before peers can connect, the site needs a certificate they trust (chapter 4) and a feed agreement for each of them (chapter 8). Leave reader mode and the management and metrics services off until you reach their chapters.

## Checklist

- [ ] `gonn` installed in `/usr/local/bin`
- [ ] User `gonn` and private directory `/var/lib/gonn`
- [ ] Site initialized, with a real certificate or a plan to install one
- [ ] `gonn.service` enabled and running
- [ ] `gonn stats` answers
- [ ] `path-identity` set
- [ ] NNTP listeners on the network addresses and firewall open

## See also

- [TLS certificates](04-tls.md)
- [Concepts](01-concepts.md), for the site directory layout
- [Running in a container](18-containers.md)
