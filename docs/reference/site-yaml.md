# `site.yaml` reference

`site.yaml` in the site directory holds the site-wide settings. Every key below can be read with `gonn operator config show`. Keys marked **live** can be changed with

```sh
gonn operator config set --site /var/lib/gonn <key> <value>
```

and take effect at once. The others are changed by editing the file: **reload** keys with `gonn reload`, **restart** keys with a restart of `gonn serve`.

The file must contain exactly one YAML document. Unknown keys are errors. `config set` saves only the values that changed and keeps comments and key order; it refuses to save over a file that does not parse. The handbook chapter on [configuration](../handbook/05-configuration.md) explains how changes are applied.

## Example

The file `gonn init` writes, with every default:

```yaml
path-identity: gonn
transit:
    enabled: true
    implicit-tls: 127.0.0.1:1564
    starttls: 127.0.0.1:1118
reader:
    enabled: false
    implicit-tls: 127.0.0.1:1563
    starttls: 127.0.0.1:1119
management:
    enabled: false
    address: 127.0.0.1:8443
metrics:
    enabled: false
    address: 127.0.0.1:9564
articles:
    max-bytes: 131072
    history-window: 2160h0m0s
    expire-at: "03:14"
    crosspost-limit: 5
    owner-withdrawal-window: 720h0m0s
tls:
    certificate: tls/cert.pem
    key: tls/key.pem
paths:
    storage: storage
    peers: peers
    control-socket: run/control.sock
```

## Keys

### Site

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `path-identity` | Netnews site name | `gonn` | live | This site's name in `Path`, and the domain of generated Message-IDs. Set it to a fully qualified name before exchanging articles. |
| `mail-complaints-to` | mailbox | none | live | Abuse address added to `Injection-Info` on local posts. Empty removes it. |

### Transit service

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `transit.enabled` | boolean | `true` | live | Accept peer connections. |
| `transit.implicit-tls` | address | `127.0.0.1:1564` | live | Implicit TLS listener. Empty: none. |
| `transit.starttls` | address | `127.0.0.1:1118` | live | Mandatory STARTTLS listener. Empty: none. |

When enabled, at least one address is required.

### Reader service

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `reader.enabled` | boolean | `false` | live | Accept newsreader connections. |
| `reader.implicit-tls` | address | `127.0.0.1:1563` | live | Implicit TLS listener. Empty: none. |
| `reader.starttls` | address | `127.0.0.1:1119` | live | Mandatory STARTTLS listener. Empty: none. |

When enabled, at least one address is required.

### Management service

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `management.enabled` | boolean | `false` | live | Serve the HTTPS subscription API, web app, and authenticated `/metrics`. |
| `management.address` | address | `127.0.0.1:8443` | live | HTTPS listener. Required when enabled. |

### Metrics

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `metrics.enabled` | boolean | `false` | live | Serve metrics over plain HTTP, without authentication. The output names every peer; see the [metrics reference](metrics.md#endpoints) for what it reveals. |
| `metrics.address` | address | `127.0.0.1:9564` | live | Plain HTTP listener. Required when enabled. gonn logs a warning at start, on `reload` and on `config set` while the listener is bound to an address other than loopback. |
| `metrics.token-file` | path | none | live | File holding the bearer token for `/metrics` on the management listener. Without it, that endpoint does not exist. The file is read on each request. It must be a regular file that group and others cannot read; see [below](#secret-files). |

### Articles

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `articles.max-bytes` | integer, bytes | `131072` | live | Largest article accepted from peers or readers. |
| `articles.history-window` | duration | `2160h` | live | How long history remembers a Message-ID, and the oldest `Date` accepted. Also the posting cutoff for retired cycbuffs. |
| `articles.expire-at` | `HH:MM` | `03:14` | live | Daily expiry time, server-local. |
| `articles.crosspost-limit` | integer | `5` | live | Most distinct groups in a reader post. |
| `articles.owner-withdrawal-window` | duration | `720h` | live | How long a reader can cancel or supersede their own post. Applies to posts made after the change. |

All values must be positive.

### TLS

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `tls.certificate` | path | `tls/cert.pem` | reload | PEM certificate chain, leaf first. |
| `tls.key` | path | `tls/key.pem` | reload | PEM private key matching the certificate. It must be a regular file that group and others cannot read; see [below](#secret-files). |

`config set` accepts these keys, but changing one alone fails because the pair no longer matches. Edit both in the file and reload. gonn re-reads the files on `reload` and every 12 hours.

### Secret files

`tls.key` and `metrics.token-file` name files that hold secrets. Like the peer files and `readers.yaml`, each must be a regular file with no permission bits for group or others (mode `0600` or `0400`, owned by the daemon user). A symbolic link is judged by the file it names. Otherwise gonn refuses with `<path> must be a private regular file`:

- `gonn serve` does not start;
- `gonn reload` and `config set` fail and keep the running configuration;
- the 12-hour certificate check keeps the certificate in use and logs `TLS certificate refresh failed` with the same error at each check until the key is private again;
- a token file that becomes readable while gonn runs makes `/metrics` on the management listener answer `503` (see the [metrics reference](metrics.md#endpoints)).

A missing token file is not refused; the endpoint answers `503` until it exists. The `tls-ca` files of outbound peers hold public certificates and are not checked.

### Paths

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `paths.storage` | path | `storage` | restart | Directory for cycbuffs and `metadata.sqlite`. |
| `paths.peers` | path | `peers` | restart | Directory with one subdirectory per peer. |
| `paths.control-socket` | path | `run/control.sock` | restart | Control socket. Its directory must be owned by the daemon user and private to it. |

All are required.

## Types

| Type | Format |
|---|---|
| boolean | `true` or `false`. `config set` also accepts `1`, `0`, `t`, `f`. |
| address | `host:port` with a numeric port. IPv6 hosts in brackets: `[::]:563`. |
| duration | Go duration with units `h`, `m`, `s`, `ms`. No days: 90 days is `2160h`. |
| path | Relative to the site directory, or absolute. |
| mailbox | An RFC 5322 address in printable ASCII, such as `abuse@example.net`. |

## Retired keys

A `withdrawal` section from older versions is accepted and ignored, and is dropped the next time gonn saves the file.
