# 18. Running in a container

This chapter takes you from a Linux server with an empty disk to a gonn site in a container that starts at boot. It uses Podman without root, under a user `gonn` made for it. It takes the place of chapter 3; for everything else the other chapters hold, with the [differences](#the-other-chapters-in-a-container) listed below.

You will:

1. prepare the server as root: the user, the file system, and the firewall,
2. create the site as `gonn`,
3. let systemd run it,
4. check it and open its services.

You need a Linux server with systemd and Podman 5 or later. Older versions of Podman use another network by default and lack some settings of the unit.

## The layout

| On the host | In the container | Holds |
|---|---|---|
| `/etc/gonn`, on the system disk | `/etc/gonn` | The site directory, `/etc/gonn/site`, and your certificate |
| `/var/spool/news`, an XFS file system of its own | `/var/spool/news` | The storage directory, `/var/spool/news/gonn`, with all data: buffers, article store, databases, and the queues of your peers |

Both directories have the same path inside and outside, so the paths in `site.yaml` and in messages hold in both places. gonn writes nowhere else. The rest of the container is read-only, and goes away when the container stops.

**`/etc/gonn` holds no data, but must be writable.** gonn saves settings, accounts and peers there, and its control socket is there too. All of it is small.

Choose the size of `/var/spool/news` by [chapter 2](02-planning.md#disk). With less than [`GONN_MIN_FREE`](../reference/environment.md#free-space) free there, 1 GiB by default, gonn takes no articles. The free space of the system disk does not matter to it.

In the container gonn runs as the user and group 119. The option `--userns=keep-id:uid=119,gid=119` makes that the same as the user `gonn` on the host, whatever number that user has there. So all files on the host belong to `gonn`.

## Prepare the server

Run the commands of this section as root.

### Podman and the user

Install Podman with `dnf install podman` or `apt install podman`. Then create the user:

```sh
useradd --create-home --shell /bin/bash gonn
loginctl enable-linger gonn
grep '^gonn:' /etc/subuid /etc/subgid
```

Lingering lets the user's services start at boot and run on when nobody is logged in. `grep` must print a line from each file, such as `/etc/subuid:gonn:100000:65536`: Podman needs these numbers for the other users in the container. `useradd` assigns them to ordinary users, but not to those made with `--system`.

### The file system

The example takes the empty disk `/dev/vdb`. **`mkfs.xfs` erases what is on the disk**; it refuses if it finds a file system there.

```sh
mkfs.xfs /dev/vdb
mkdir -p /var/spool/news
echo "UUID=$(blkid -s UUID -o value /dev/vdb) /var/spool/news xfs defaults 0 0" >> /etc/fstab
systemctl daemon-reload
mount /var/spool/news
install -d -o gonn -g gonn -m 0700 /var/spool/news /etc/gonn
```

Give the directory to `gonn` after you mount the file system, as here. The directory beneath the mount then still belongs to root. If the file system is missing one day, gonn does not start, and cannot fill the system disk by mistake.

### SELinux

Skip this if `getenforce` prints `Disabled` or does not exist. The policy has its own labels for `/etc/gonn` and `/var/spool/news`, and a container may not use files with them. The volume option `:Z` gives both directories a label for one container at each start. Two things follow.

**Do not start a second container on the same directories.** It would take the label for itself, and the first could lose its files. Run gonn's commands with `podman exec`, as [the script below](#run-gonns-commands) does, and `podman run` only while the site is stopped.

**Enter the label in the policy as well.** `restorecon`, or a relabelling of the whole system, would otherwise bring the old labels back, and gonn could not reach its files until you restart it:

```sh
semanage fcontext -a -t container_file_t '/etc/gonn(/.*)?'
semanage fcontext -a -t container_file_t '/var/spool/news(/.*)?'
restorecon -R -F /etc/gonn /var/spool/news
```

On Red Hat's systems and their relatives, `semanage` is in the package `policycoreutils-python-utils`.

### The firewall and the standard ports

An ordinary user may not open ports below 1024, so a container without root cannot publish 119 and 563. Let it publish high ports, and let the firewall lead the standard ports there. Peers and readers use the same two NNTP ports. The example uses these:

| Service | Port of the host | Clients connect to |
|---|---|---|
| NNTP, implicit TLS | 1563 | 563 |
| NNTP, STARTTLS | 1119 | 119 |
| Web apps | 8443 | 8443 |

Open only the ports of services you offer. If you change a rule later, remove the old one first. A site upgraded from separate ports for peers and readers may need the old peer ports redirected for a while, until its peers have moved to 563 and 119 ([chapter 16](16-upgrading.md#one-nntp-listener-pair-2026-12-20)).

**With firewalld:**

```sh
firewall-cmd --permanent --add-port=8443/tcp
firewall-cmd --permanent --add-forward-port=port=563:proto=tcp:toport=1563
firewall-cmd --permanent --add-forward-port=port=119:proto=tcp:toport=1119
firewall-cmd --permanent --add-rich-rule='rule family="ipv6" forward-port port="563" protocol="tcp" to-port="1563"'
firewall-cmd --permanent --add-rich-rule='rule family="ipv6" forward-port port="119" protocol="tcp" to-port="1119"'
firewall-cmd --reload
```

`--add-forward-port` covers IPv4 only, so IPv6 needs the two rich rules. The commands change the default zone; add `--zone=` if the network is in another one. The ports 1563 and 1119 need not be opened themselves.

**With nftables,** put this into a file, for example `/etc/nftables-gonn.nft`:

```text
table inet gonn
delete table inet gonn

table inet gonn {
    chain prerouting {
        type nat hook prerouting priority dstnat; policy accept;
        fib daddr type local tcp dport 563 redirect to :1563
        fib daddr type local tcp dport 119 redirect to :1119
    }
}
```

The first two lines remove an older version, so you can load the file again after a change. It covers IPv4 and IPv6, and only connections to the server itself. Load it, and accept the connections where you filter them. The chain in this example is that of [chapter 3](03-installing.md#open-the-nntp-service-to-the-network):

```sh
nft -f /etc/nftables-gonn.nft
nft add rule inet filter input ct status dnat tcp dport '{ 1119, 1563 }' accept
nft add rule inet filter input tcp dport 8443 accept
```

The filter sees the new port, not 119 or 563. `ct status dnat` accepts only redirected connections. To keep all this after a restart of the server, add `include "/etc/nftables-gonn.nft"` and the two filter rules to the file that the service `nftables` loads: `/etc/nftables.conf` on Debian and Ubuntu, `/etc/sysconfig/nftables.conf` on Red Hat's systems.

The redirect keeps the client's address. What it does not cover:

- **Connections from the server to itself.** They do not pass these rules, and 119 and 563 are refused. On the server, use 1119 and 1563.
- **IPv6, with a rule for IPv4 only.** If the name of your server has an IPv6 address, clients try that first.

firewalld's rules also catch connections that the server only passes on, for example from its virtual machines to a news server elsewhere, if they come in through the same zone.

#### Without a redirect: a lower limit

Instead you can allow ordinary users to open ports from 119 up:

```sh
echo 'net.ipv4.ip_unprivileged_port_start=119' > /etc/sysctl.d/90-gonn.conf
sysctl -p /etc/sysctl.d/90-gonn.conf
```

This holds for IPv6 too. The price is that **every** user on the server may then open any free port from 119 up, also one that a system service should have. In the unit, publish `563:1563` in place of `1563:1563`, and `119:1119` in place of `1119:1119`; open 119 and 563 in the firewall.

### The log on disk

gonn's log goes to the journal of systemd. An ordinary user can read their part of it only if the journal is kept on disk. Where `/var/log/journal` does not exist, as on Red Hat's systems by default, create it:

```sh
mkdir -p /var/log/journal
systemd-tmpfiles --create --prefix /var/log/journal
journalctl --flush
```

If gonn runs already, restart it. Until then `gonn` still finds no journal.

## Create the site

From here on, work as `gonn`:

```sh
su - gonn
```

Let each shell of that user know where its systemd is, which `su` does not:

```sh
echo 'export XDG_RUNTIME_DIR=/run/user/$(id -u)' >> ~/.bashrc
export XDG_RUNTIME_DIR=/run/user/$(id -u)
```

Fetch the image. `latest` would also work, but with a number you decide when to upgrade:

```sh
podman pull ghcr.io/isotopp/gonn:0.5.1
```

Create the site. Do this only while no container of the site runs:

```sh
podman run --rm --read-only --userns=keep-id:uid=119,gid=119 \
    -v /etc/gonn:/etc/gonn:Z -v /var/spool/news:/var/spool/news:Z \
    ghcr.io/isotopp/gonn:0.5.1 init --storage /var/spool/news/gonn
```

Do not leave out `--storage`: the data would end up in `/etc/gonn/site/storage`. Check it:

```sh
ls /var/spool/news/gonn
grep '^  storage:' /etc/gonn/site/site.yaml
```

This must print `default.cycbuff`, `junk.cycbuff` and `spam.cycbuff`, and `  storage: /var/spool/news/gonn`.

## The unit

systemd runs the container from a Quadlet file: a description of the container from which Podman makes a service. Copy [`docs/examples/quadlet/gonn.container`](../examples/quadlet/gonn.container) from gonn's source to its place:

```sh
mkdir -p ~/.config/containers/systemd
cp gonn.container ~/.config/containers/systemd/
```

Set your time zone in the line `Environment=TZ=`: the daily expiry runs by it. Then choose the [ports](#ports), and start gonn:

```sh
systemctl --user daemon-reload
systemctl --user start gonn
systemctl --user status gonn
```

There is nothing to enable. The section `[Install]` in the file makes the service start at boot. After each change to the file, run `systemctl --user daemon-reload` and `systemctl --user restart gonn`.

What the unit does:

- **Mounts the two directories**, and makes the rest read-only.
- **Uses the network `pasta`**, with which gonn sees the addresses of its clients. The [login limits](15-security.md#logins) count by address. With a network made by `podman network create`, or with `slirp4netns`, all clients have the same address, and one who guesses passwords locks out the others. A [legacy peer](#legacy-peers-and-the-network) cannot be used there at all.
- **Checks gonn's health** once a minute with `gonn stats`. `podman ps` shows `healthy` or `unhealthy`, and `starting` for up to a minute after a start. Nothing else happens, so watch the site as in [chapter 11](11-monitoring.md). During the first five minutes a failed check does not count, because gonn [checks its article store](13-backup-and-recovery.md#crash-recovery) before it answers.
- **Waits up to 60 seconds on stop**, for the reason in [chapter 3](03-installing.md#run-under-systemd). Podman alone would kill gonn after 10 seconds. `TimeoutStopSec` is longer than that, so that systemd does not interrupt Podman.
- **Starts gonn again after a crash.** After `podman stop gonn` it stays down, so use `systemctl --user stop`, `start` and `restart`.

### Ports

In a container nobody can reach a listener on `127.0.0.1`. So each listener needs two lines in the unit: a variable that sets gonn's address to all addresses of the container, and `PublishPort` with the port of the host that leads to it.

| Service | Variable | `PublishPort` |
|---|---|---|
| NNTP, implicit TLS | `GONN_NNTP_IMPLICIT_TLS=[::]:1563` | `1563:1563` |
| NNTP, STARTTLS | `GONN_NNTP_STARTTLS=[::]:1119` | `1119:1119` |
| Web apps | `GONN_WEB_ADDRESS=[::]:8443` | `8443:8443` |
| Metrics | `GONN_METRICS_ADDRESS=[::]:9564` | `127.0.0.1:9564:9564` |

The first number is the port of the host, the second the port in the container. If a port of the host is taken, change only the first number, and the [firewall](#the-firewall-and-the-standard-ports) with it. The file has the lines for NNTP, which peers and readers share; those for the other services are comments. Remove the `#` before both lines of each listener you need, restart, and [turn the service on](#run-gonns-commands). Readers need no lines of their own, only `reader.enabled`.

Without an address, a port is open on all IPv4 and IPv6 addresses of the host. With one, it is open only there: `192.0.2.10:1563:1563`. An IPv6 address goes in brackets.

The plain metrics listener has no password. The example publishes it to the host itself, for a Prometheus there. gonn warns `plain metrics listener is not on loopback` all the same, because it only sees the container.

**To turn a listener off,** remove its `PublishPort` line and set its variable to nothing, for example `Environment=GONN_NNTP_STARTTLS=`.

**A unit from before the shared listeners stops gonn.** It sets variables for separate peer and reader listeners, which gonn no longer reads. `gonn serve` refuses to start while one of them is set, and names the variable that replaces it. Replace the four lines with the two above ([chapter 16](16-upgrading.md#one-nntp-listener-pair-2026-12-20)).

### Legacy peers and the network

gonn knows a [legacy peer](08-peers.md#legacy-peers) by its address, so the address must reach the container unchanged:

| Network of the container | gonn sees |
|---|---|
| `pasta`, as in the example | The address of the client |
| One made with `podman network create`, or `slirp4netns` | The same address for all clients. **Use no legacy peers.** |
| Anything else, or a proxy or load balancer before port 119 | Unknown: check it |

**Never enter an address that all clients share**, such as one that Podman uses inside. Everybody who reaches port 119 could then feed you without a login.

Before you enter a peer, see which address gonn has for another machine, as [below](#check-the-site): log in with a wrong password, and read `addr=` in the line `login failed`. For port 119, use:

```sh
openssl s_client -quiet -crlf -connect news.example.net:119 -starttls nntp
```

Compare with a second machine: the two lines must differ. Once the peer is entered, [the check in recipe E](08-peers.md#recipe-e-inn-feeds-ourside-without-tls) shows whether gonn knows it. In the other direction, theirside must enter the address with which your server connects to it. Its log shows that address if you are not sure.

If the firewall redirects port 119 to 1119, its filter sees 1119. To let in only the peer:

```sh
nft add rule inet filter input ct status dnat ip saddr <the peer's address> tcp dport 1119 accept
```

### What belongs in the unit, and what in `site.yaml`

A variable in the unit beats `site.yaml`. `gonn config set` then still saves the value, and says that the variable holds:

```console
$ gonn config set nntp.starttls '[::]:1234'
updated nntp.starttls in site.yaml; GONN_NNTP_STARTTLS still sets the value in use
```

So keep in the unit only what belongs to the container: the addresses of the listeners, beside their ports, and `TZ`. Keep everything else in `site.yaml`, where `gonn config set` and `gonn reload` change it without a restart.

## Run gonn's commands

gonn's commands talk to the running gonn through a socket in the container's site directory, so run them in the container. A small script named `gonn` does that:

```sh
mkdir -p ~/.local/bin
cat > ~/.local/bin/gonn <<'END'
#!/bin/sh
# Runs gonn in its container. It passes on a terminal, for password prompts.
tty=
[ -t 0 ] && [ -t 1 ] && tty=--tty
exec podman exec --interactive $tty gonn gonn "$@"
END
chmod 755 ~/.local/bin/gonn
```

Leave the shell with `exit` and become `gonn` again with `su - gonn`, so that the shell finds the script. Then:

```sh
gonn stats
gonn config set path-identity news.example.net
```

The image knows the site directory, so leave out `--site`. A file named in a command must be in the container. Pass it on standard input instead: `--password-file - < upstream.pw`.

Turn on the services whose ports you opened:

```sh
gonn config set reader.enabled true
gonn config set web.enabled true
gonn config set metrics.enabled true
```

The [admin interface](20-admin-interface.md) needs its own switch and an account. The script passes on the prompt for the password:

```sh
gonn config set web.admin true
gonn admin add kris
```

It is on the port of the web apps. Before you open that port to the world, read how to [limit `/admin/`](20-admin-interface.md#limit-it-to-some-addresses): in a container that needs a [reverse proxy](#other-programs-on-the-same-server) too. The accounts are in `/etc/gonn/site/admins.yaml`, and the journal and the history of the metrics in `/var/spool/news/gonn`, so they stay when the container is replaced, as in an [upgrade](#upgrade).

## Check the site

```console
$ podman ps --format '{{.Names}} {{.Status}}'
gonn Up 2 minutes (healthy)
$ gonn stats
gonn is running
NNTP implicit TLS: [::]:1563
NNTP STARTTLS: [::]:1119
...
admission: running
```

`gonn stats` shows the ports in the container. Now check from **another** machine that the port is open and that gonn sees the right address. Connect, log in with a wrong name and password, and leave:

```console
$ openssl s_client -quiet -crlf -connect news.example.net:563
...
201 gonn ready
AUTHINFO USER nobody
381 Password required
AUTHINFO PASS wrong
481 Authentication rejected
```

Port 563 tries the redirect too. The log must have the address of that machine:

```console
$ journalctl --user -u gonn | grep 'login failed'
... WARN login failed service=transit user=nobody addr=198.51.100.7
```

A connection from the server to itself is no test. gonn sees it with another address, such as the server's own or one that Podman uses inside.

Finally restart the server at a quiet moment, and see that gonn comes back without a login: `ps -u gonn` shows `gonn serve`.

## The log

```sh
journalctl --user -u gonn --since today
podman logs --since 1h gonn
```

The first shows everything since the journal began, with Podman's own messages. The second shows only gonn's lines, and only since the container started. Both read the journal, so `gonn` needs it [on disk](#the-log-on-disk). Root can read the log with `journalctl _SYSTEMD_USER_UNIT=gonn.service`.

## The certificate

`gonn init` makes a certificate for `localhost`. For a real one, put the chain and the key into `/etc/gonn/tls`, and continue as in [chapter 4](04-tls.md#on-an-existing-site). Both files, and the directory, must belong to `gonn`, and the key must have the mode `0600`. The paths in `site.yaml` are those in the container, which are the same:

```yaml
tls:
  certificate: /etc/gonn/tls/cert.pem
  key: /etc/gonn/tls/key.pem
```

Then run `gonn reload`.

The certificate is renewed on the host. The hooks for [certbot](04-tls.md#lets-encrypt-with-certbot) and [Apache](04-tls.md#apache-mod_md) need three changes for the container: the site directory, the owner of the files, and the way to reload. This makes them in the hook for certbot:

```sh
sed -e 's|^site_dir=.*|site_dir=/etc/gonn/site|' \
    -e 's|-o root |-o gonn |' \
    -e "s|/usr/sbin/runuser .*; then|/usr/sbin/runuser -l gonn -c 'podman exec gonn gonn reload'; then|" \
    docs/examples/tls/certbot-deploy-hook > gonn-hook
```

For Apache, put `gonn-md-message` in place of `certbot-deploy-hook`. Install the result as chapter 4 says. For another ACME client, let its hook copy the files and then run, as root:

```sh
runuser -l gonn -c 'podman exec gonn gonn reload'
```

## Upgrade

The image `0.3.1` holds gonn `v0.3.1`. [Chapter 16](16-upgrading.md#version-numbers) says what the numbers mean, and what to do [before an upgrade](16-upgrading.md#before-you-upgrade). Then:

```sh
podman pull ghcr.io/isotopp/gonn:0.3.1
sed -i 's|^Image=.*|Image=ghcr.io/isotopp/gonn:0.3.1|' ~/.config/containers/systemd/gonn.container
systemctl --user daemon-reload
systemctl --user restart gonn
gonn version
```

Pull the image first: gonn is then down for a second or so, and not for the time of the download. To go back, put the old number into the file in the same way. The limits of [chapter 16](16-upgrading.md#going-back) hold. When you no longer need the old image, remove it with `podman image rm ghcr.io/isotopp/gonn:0.5.1`.

**On a site from before the spam filter,** the first check or rule that you set to `drop` makes a buffer of 64 MiB in `/var/spool/news/gonn`. Do it with `gonn spam mode` through [the script](#run-gonns-commands), and see that there is room. A variable such as `GONN_SPAM_BODY=drop` in the unit makes no buffer ([chapter 19](19-spam-filter.md#switch-a-check-to-drop)).

## Backup

A backup must cover **both** directories. `/etc/gonn` has the settings, accounts and peers, and `/var/spool/news/gonn` has all data. [Chapter 13](13-backup-and-recovery.md) says what each file is worth. Run its commands on the host as `gonn` or root, also `sqlite3`, which the image does not have. For a copy of everything from one moment, stop gonn:

```sh
umask 077
systemctl --user stop gonn
tar --create --file /backup/gonn-$(date +%F).tar -C / etc/gonn var/spool/news/gonn
systemctl --user start gonn
```

Without a stop, copy the settings first, and then take a snapshot of `/var/spool/news`, which has all data from one moment. XFS has no snapshots of its own, so this needs LVM or a virtual disk that has them:

```sh
umask 077
tar --create --gzip --file /backup/gonn-etc-$(date +%F).tar.gz --exclude=control.sock -C / etc/gonn
```

[Chapter 13](13-backup-and-recovery.md#settings-and-data-from-different-times) says what happens if the two copies do not fit together. Keep a copy of the Quadlet file too.

## GnuPG in the image

The image also has GnuPG 1.4.23, as `/usr/local/bin/gpg1`, which is where gonn looks for it, so signed control messages take effect without further steps ([chapter 7](07-groups.md#signed-messages-take-effect-at-once)). `gonn stats` [shows that it works](05-configuration.md#gnupg-for-signed-control-messages), and that section says why it is this old version.

It is a program of its own, not a part of gonn, under the GNU General Public License, version 3 or later. The image has the text of the licence in `/usr/share/licenses/gnupg/COPYING`. The program is built from the [source of GnuPG 1.4.23](https://gnupg.org/ftp/gcrypt/gnupg/gnupg-1.4.23.tar.bz2) with one correction, for the flaw CVE-2025-68973; the `Containerfile` in gonn's source has the commands.

## Other programs on the same server

The container has a network of its own, so the rest of the server is not where gonn would look for it.

**A reverse proxy before the web apps.** Publish the port only to the host, with `PublishPort=127.0.0.1:8443:8443`, leave it closed in the firewall, and set up the proxy as in [chapter 5](05-configuration.md#behind-a-reverse-proxy). gonn does not see the proxy as `127.0.0.1`, but with an address of the server. To find it, log in through the proxy with a wrong password, and take the address from the line `login failed`. Give that one to `web.trusted-proxies`:

```sh
gonn config set web.trusted-proxies 192.0.2.10
```

The proxy runs on the host and sees the addresses of the browsers, so its lines that [limit `/admin/`](20-admin-interface.md#with-a-reverse-proxy) work as they are.

**A mail server for moderated groups.** In the container, `127.0.0.1` and the server's own address both mean the container. Let the mail server's name lead to the host, with a line in the section `[Container]` of the unit:

```ini
AddHost=mail.example.net:host-gateway
```

The mail server must then listen on an address of the server, not only on `127.0.0.1`.

## The other chapters in a container

| Where they say | In a container |
|---|---|
| `/var/lib/gonn` | `/etc/gonn/site` |
| `/var/lib/gonn/storage` | `/var/spool/news/gonn` |
| `gonn ... --site /var/lib/gonn` | `gonn ...`, with [the script above](#run-gonns-commands) |
| `systemctl ... gonn` | `systemctl --user ... gonn` |
| `journalctl -u gonn` | `journalctl --user -u gonn` |
| `systemctl edit gonn`, and `Environment=` there | Edit `~/.config/containers/systemd/gonn.container`, with `Environment=` in the section `[Container]` |
| `GONN_... gonn serve`, or a flag of `gonn serve` | The same variable in the unit |

You can edit the files in `/etc/gonn/site` on the host as `gonn`. Run `gonn reload` afterwards.

## Troubleshooting

| Symptom | Likely cause |
|---|---|
| `systemctl --user` says `Failed to connect to bus: No medium found` | `XDG_RUNTIME_DIR` is not set ([above](#create-the-site)), or lingering is off. |
| `Unit gonn.service not found` | Podman could not read the Quadlet file. `/usr/libexec/podman/quadlet -user -dryrun` says why. |
| `Listen failed for HOST TCP port */119: Permission denied` | The unit publishes a port below 1024. Use a [redirect, or lower the limit](#the-firewall-and-the-standard-ports). |
| Port 563 is refused, and 1563 answers | The redirect is missing, also for IPv6 alone, or you try it from the server itself. |
| `permission denied` for `/etc/gonn/site` or a file in it | `keep-id` without `uid=119,gid=119`, files that do not belong to `gonn`, or with [SELinux](#selinux) a missing `:Z`. |
| `open /var/spool/news/gonn/metadata.sqlite: no such file or directory` | The file system is not mounted. |
| `cannot make storage directory …: … does not exist; its filesystem may not be mounted` | A wrong path after `--storage`. |
| `mkdir /var/spool/news/gonn: read-only file system` | `gonn init` without the volume for `/var/spool/news`. |
| `lsetxattr(label=...) /var/spool/news: operation not permitted` | With SELinux: the file system is not mounted, so the directory belongs to root. |
| A legacy peer gets `483 Encryption required` | gonn sees it with [another address](#legacy-peers-and-the-network) than you entered. |
| Clients connect, but the connection closes at once | The listener is still on `127.0.0.1` in the container, or the service is off. `gonn stats` shows both. |
| `gonn config set` changes nothing | A variable in the unit [sets the value](#what-belongs-in-the-unit-and-what-in-siteyaml). |
| `journalctl --user` finds no files | The journal is not [kept on disk](#the-log-on-disk), or gonn was not restarted since. |

## Checklist

- [ ] User `gonn` with lingering and its lines in `/etc/subuid` and `/etc/subgid`
- [ ] `/var/spool/news` mounted from `/etc/fstab`; both directories belong to `gonn`
- [ ] With SELinux, the labels in the policy
- [ ] Site made with `--storage`, so `/etc/gonn` holds no data
- [ ] Ports published, open in the firewall, and 119 and 563 redirected
- [ ] `podman ps` says `healthy`
- [ ] The log has the right address for a client on another machine
- [ ] A real certificate, and a hook that reloads it
- [ ] A backup of both directories
- [ ] gonn back by itself after a restart of the server

## See also

- [Configuration](05-configuration.md)
- [Adding peers](08-peers.md)
- [Upgrading](16-upgrading.md)
