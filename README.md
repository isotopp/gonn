# gonn

Build the executable with `go build -mod=vendor -o gonn .`.

Initialize a site and run it in the foreground.

```sh
./gonn init --site ./news
./gonn serve --site ./news
```

Initialization generates a self-signed certificate for localhost. To use an existing PEM certificate chain and private key, pass both `--tls-cert` and `--tls-key` to `gonn init`.

The transit listener defaults to implicit TLS on loopback port 1564 and mandatory STARTTLS on loopback port 1118. A remote peer will need a reachable listen address and TLS credentials it trusts. Use the NNTP port that matches the peer's TLS mode.

Use the same site directory when administering the daemon from another terminal.

```sh
./gonn stats --site ./news
./gonn operator config show --site ./news
./gonn operator config set --site ./news transit.implicit-tls 127.0.0.1:2563
```

Use operator commands for routine changes. To apply a manual edit to `site.yaml`, run `gonn reload --site ./news`. A failed reload preserves the running settings. Changes to paths under `paths` take effect after a restart.

Run administrative commands as the daemon's OS user. The default control socket is `run/control.sock` inside the site directory. If you configure a different socket path, its parent directory must exist, belong to the daemon user, and allow access only to that user.

Manage the carried-group catalogue through the running daemon.

```sh
./gonn operator group add --site ./news local.admin --moderated
./gonn operator group moderate --site ./news local.admin false
./gonn operator group list --site ./news
./gonn operator group remove --site ./news local.admin
```

Group policies accept comma-separated exact names such as `comp.test`, hierarchy patterns such as `comp.*`, and an explicit catch-all `*`. A leading `!` excludes matching groups. An empty policy selects no groups. More specific matches take precedence and denying patterns win ties. Storage rules use the first matching rule in configuration order.

Transit accepts authenticated `IHAVE` offers for articles with at least one carried newsgroup. The default article size limit is 131,072 bytes and the default posting-age window is 90 days. Set `articles.max-bytes` or `articles.history-window` with `gonn operator config set`. The history window uses Go duration strings such as `2160h`.

Use `storage.yaml` in the site directory to set ordered storage rules, then run `gonn reload`. The final rule must match all groups. A rule may choose the default cycbuff or remember only the Message-ID in history by selecting `trash`.

```yaml
rules:
  - name: discard-test
    groups: local.test
    to: trash
  - name: default
    groups: '*'
    to: default
```

Configure each peer's inbound and outbound feed agreements independently. Use lowercase names for peers.

```sh
./gonn peer inbound set --site ./news upstream upstream-login
./gonn peer outbound set --site ./news downstream news.example.net:563 gonn
./gonn peer status --site ./news downstream
```

The `set` commands prompt for a password without echoing it. For scripts, pass `--password-file PATH` or `--password-file -` to read from standard input. Run the same command again to rotate credentials. Use `peer inbound remove <peer>` or `peer outbound remove <peer>` to remove one agreement without changing the other.

Peer identities are stored in separate directories under the configured peers path. The identity file holds an Argon2id verifier for inbound authentication and the password the daemon needs to log in to an outbound server. Keep the peer directory and its credentials accessible to the daemon user only.

Set each peer's requested subscription and its operator-imposed limits through the running daemon.

```sh
./gonn peer subscription limit --site ./news downstream 'comp.*,!comp.test'
./gonn peer subscription request --site ./news downstream 'comp.*,kiel.*'
./gonn peer subscription show --site ./news downstream
```

An outbound subscription selects a crosspost when at least one of its groups matches both policies. The request keeps patterns outside the current limit, so widening that limit can make more groups effective for future articles.

Each peer directory contains `identity.yaml`, `allowed.yaml`, `requested.yaml`, and `effective.yaml`. The first two subscription files each use a `groups` field. The daemon publishes both expressions together in `effective.yaml` and uses that complete file on startup. Run `gonn reload` to apply hand edits to the source subscription files.
