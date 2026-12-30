# 4. TLS certificates

The NNTP and management services need TLS. The one exception are the feeds of [legacy peers](08-peers.md#legacy-peers), which have no password. The plain metrics listener has no TLS and takes no password (chapter 11). gonn never accepts a password over an unencrypted connection. One certificate and key serve all three services.

This chapter covers the certificate your site presents. The certificates of the servers your site connects to are part of setting up outbound peers (chapter 8).

## Which certificate to use

| Certificate | When it fits |
|---|---|
| The self-signed `localhost` certificate from `gonn init` | Trying gonn out on one machine. Nobody else can verify it. |
| A self-signed certificate for your host name | Peers who are willing to pin your certificate as their trust anchor. No public CA involved, but you must send every peer the new certificate before it changes. |
| A certificate from a private CA | A group of sites that run their own CA. Each peer configures that CA. |
| A public certificate, for example from Let's Encrypt | Anything on the internet, and always for readers. Peers and newsreaders trust it without extra configuration. |

Use a public certificate unless you have a reason not to. Newsreaders in particular expect one.

The certificate must name the host that peers and readers connect to, in its subject alternative names. gonn does not check this itself; the other side does.

## Install the certificate

### At initialization

Pass the certificate chain and key to `gonn init` (chapter 3):

```sh
runuser -u gonn -- gonn init --site /var/lib/gonn \
    --tls-cert /etc/gonn/tls/cert.pem --tls-key /etc/gonn/tls/key.pem
```

gonn checks that the pair loads and is currently valid, and records the absolute paths in `site.yaml`.

### On an existing site

Either replace the files at the paths the site already uses (`tls/cert.pem` and `tls/key.pem` in the site directory by default), or point the site at new paths. To point it at new paths, edit both entries together in `site.yaml`:

```yaml
tls:
  certificate: /etc/gonn/tls/cert.pem
  key: /etc/gonn/tls/key.pem
```

then apply the change:

```sh
gonn reload --site /var/lib/gonn
```

Relative paths are relative to the site directory.

### File format and permissions

- The certificate file holds the server certificate first, followed by any intermediate certificates, all in PEM. Do not include the root.
- The key file holds the matching private key in PEM. RSA and ECDSA keys both work.
- The daemon user must be able to read both. The key must be readable by nobody else: owner `gonn`, mode `0600`. gonn refuses to start or reload with a key that group or others can read ([site.yaml reference](../reference/site-yaml.md#secret-files)). If you copy the files by hand, the certificate may be owned by `root`, group `gonn`, mode `0640`, in a directory owned by `root`, group `gonn`, mode `0750`. The [hooks](#who-owns-the-directory) need a directory that belongs to `gonn`.

## Rotate the certificate

To put a new certificate into service, replace the files at the configured paths and run `gonn reload` (or `systemctl reload gonn`) as the daemon user:

```sh
gonn reload --site /var/lib/gonn
```

- New connections use the new certificate. Existing connections keep the TLS session they started with.
- If the new files are missing, malformed, expired, not yet valid, or do not match each other, `reload` reports the error and the daemon keeps serving the previous certificate.
- gonn also re-reads the certificate files every 12 hours. A renewal is therefore picked up even if the reload after it failed or never ran. Do not rely on this alone: run `reload` after every renewal so you see errors at once.

Replace the files in a way that never leaves a half-written file at the configured path: write to a temporary file in the same directory, then rename it. The hook scripts below do this. If gonn runs in a container, they need a few changes: see [chapter 18](18-containers.md#the-certificate).

### Who owns the directory

The example hooks run as root, since only root can read the files of the ACME client. But root only opens these files. The copies are written by the user `gonn`, and **the directory for them must belong to `gonn`.** So root writes nothing in a place that gonn can change.

- **If `/etc/gonn` belongs to root,** or is not there, make the directory once, as root:

  ```sh
  install -d -o gonn -g gonn -m 0700 /etc/gonn/tls
  ```

- **If `/etc/gonn` belongs to `gonn`,** as in a container or with a site in `/etc/gonn/site`, do nothing. The hook makes the directory. Do not make it as root.

If the directory belongs to somebody else, the hook changes nothing and says `the certificate was not copied`.

**If you have a hook from gonn v0.10.0 or older, replace it** and set your domain and paths in the new one. The old one wrote as root. That is safe only while `/etc/gonn` belongs to root. The old hook made `/etc/gonn/tls` for root, so the new one cannot write there. Look with `ls -ld /etc/gonn/tls` that it is a directory and not a link, give it to `gonn`, and run the new hook once by hand:

```sh
chown -h gonn:gonn /etc/gonn/tls
runuser -u gonn -- chmod 0700 /etc/gonn/tls
```

## Let's Encrypt with certbot

certbot keeps its files in `/etc/letsencrypt`, readable only by root. Rather than open that up, copy the certificate to a directory the daemon can read, after every renewal, with a deploy hook.

1. Get the certificate with any certbot method that suits the host, for example:

   ```sh
   certbot certonly --standalone -d news.example.net
   ```

   The standalone method needs port 80 free. Use `--webroot` or a DNS plugin if a web server already runs on the host.

2. See that the [directory for the copies](#who-owns-the-directory) belongs to `gonn`. Install the hook [`docs/examples/tls/certbot-deploy-hook`](../examples/tls/certbot-deploy-hook) as root, after setting the domain and paths at its top:

   ```sh
   install -o root -g root -m 0755 docs/examples/tls/certbot-deploy-hook \
       /etc/letsencrypt/renewal-hooks/deploy/gonn
   ```

   certbot runs it after each successful renewal. It copies `fullchain.pem` and `privkey.pem` to `/etc/gonn/tls`, as `cert.pem` and `key.pem`, owned by `gonn` with mode `0600`, and runs `gonn reload`.

3. Run the hook once by hand to make the first copy:

   ```sh
   RENEWED_LINEAGE=/etc/letsencrypt/live/news.example.net \
       /etc/letsencrypt/renewal-hooks/deploy/gonn
   ```

4. Point the site at `/etc/gonn/tls/cert.pem` and `/etc/gonn/tls/key.pem`, either with `gonn init --tls-cert ... --tls-key ...` for a new site, or by editing `site.yaml` and reloading for an existing one.

5. Check that renewal works end to end:

   ```sh
   certbot renew --dry-run
   ```

   A dry run does not run deploy hooks. After the first real renewal, check the certificate dates as shown in [Check what the site presents](#check-what-the-site-presents).

## Apache mod_md

If Apache on the same host manages the certificate with `mod_md`, use its `MDMessageCmd` hook. Apache's `installed` event runs after a renewed certificate has been activated, as root, so the hook can read the key from Apache's store. ([Apache MDMessageCmd documentation](https://httpd.apache.org/docs/2.4/mod/mod_md.html#mdmessagecmd))

1. See that the [directory for the copies](#who-owns-the-directory) belongs to `gonn`. Install [`docs/examples/tls/gonn-md-message`](../examples/tls/gonn-md-message) as `/usr/local/sbin/gonn-md-message`, owned by root, after setting the domain, Apache's `MDStoreDir`, and the paths at its top. The example assumes an RSA certificate; for other key types use the filenames actually in the store. ([Apache certificate store filenames](https://github.com/apache/httpd/blob/2.4.x/modules/md/md_store.c))

2. Add to Apache's server configuration, or add the gonn copy to an existing hook:

   ```apache
   MDMessageCmd /usr/local/sbin/gonn-md-message
   ```

3. After Apache has installed its first certificate, run the hook once by hand as root:

   ```sh
   /usr/local/sbin/gonn-md-message installed news.example.net
   ```

4. Point the site at `/etc/gonn/tls/cert.pem` and `/etc/gonn/tls/key.pem` as in step 4 for certbot.

## Other ACME clients

Any ACME client works if it can run a command after renewal. The command must:

1. as root, read the full chain and the key, and let the daemon user write them into its directory, through a temporary file and a rename;
2. run `gonn reload --site /var/lib/gonn` as the daemon user.

Use either example hook as a starting point.

## A self-signed certificate for your host name

For a test network, or peers who agree to pin your certificate, create a self-signed certificate that names your host:

```sh
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 825 \
    -subj /CN=news.example.net -addext subjectAltName=DNS:news.example.net \
    -keyout key.pem -out cert.pem
```

Install the pair as described above and send `cert.pem` (never `key.pem`) to each peer. A gonn peer passes it to `gonn peer outbound set` with `--tls-ca`; an INN peer configures it as the trusted CA for the connection. Each peer has to install your new certificate before you rotate it, so pick a long lifetime and keep a calendar reminder.

The certificate `gonn init` generates names only `localhost` and the loopback addresses, and expires after one year.

## Check what the site presents

Check from another machine, through the same name peers and readers use. For an implicit-TLS listener:

```sh
openssl s_client -connect news.example.net:563 -servername news.example.net </dev/null 2>/dev/null \
    | openssl x509 -noout -subject -issuer -dates
```

For a STARTTLS listener:

```sh
openssl s_client -connect news.example.net:119 -starttls nntp -servername news.example.net </dev/null 2>/dev/null \
    | openssl x509 -noout -subject -issuer -dates
```

`notAfter` should move forward after each renewal. Monitor it so that a broken renewal does not go unnoticed: chapter 11 shows how to alert on it with a Prometheus blackbox probe.

## Troubleshooting

| Symptom | Likely cause |
|---|---|
| `gonn reload` reports `failed to find any PEM data` | The file is empty, not PEM, or was read while being written. |
| `gonn reload` reports `private key does not match public key` | Certificate and key are from different renewals. Copy both again. |
| `gonn reload` reports `outside its validity period` | The certificate has expired or is not valid yet. Check the server's clock too. |
| `gonn reload` reports `permission denied` | The daemon user cannot read the file or one of its directories. |
| Peers or readers report a name mismatch | The certificate does not list the host name they connect to. |
| Peers report an unknown authority | The chain is missing its intermediate certificates, or the peer does not trust your private CA or self-signed certificate. |
| `gonn serve` will not start | At startup the certificate must load; unlike `reload`, there is no previous certificate to fall back on. Fix the files and start again. |

## See also

- [Installing a server](03-installing.md)
- [Concepts](01-concepts.md)
