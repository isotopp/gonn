# gonn

gonn is a Usenet news server in the INN tradition: one executable that exchanges articles with peers over NNTP, stores them in cyclic buffers, serves them to newsreaders, and lets peers manage their feeds over HTTPS. It runs on Linux and macOS.

## Quick start

Build the executable:

```sh
CGO_ENABLED=0 go build -mod=vendor -o gonn ./cmd/gonn
```

`make build` runs the same command. `make help` lists the other targets, including the tests.

`make vulncheck` checks the dependencies and the Go standard library against the Go vulnerability database with `govulncheck`. It needs network access to `vuln.go.dev` and to the Go module proxy, so it is not part of `make check`; there is no CI, so run it by hand before a release and after changing dependencies or the Go version.

Create a site and run it in the foreground:

```sh
./gonn init --site ./news
./gonn serve --site ./news
```

`init` creates a self-signed certificate for `localhost` and a 1 GiB article buffer. To use an existing certificate, pass `--tls-cert` and `--tls-key`. All listeners start on loopback.

From another terminal, as the same user, look at the running site and change it:

```sh
./gonn stats --site ./news
./gonn config set --site ./news path-identity news.example.net
./gonn group add --site ./news local.test
./gonn config set --site ./news reader.enabled true
./gonn reader add --site ./news alice --groups 'local.*'
```

Then read and post in `local.test` with a newsreader on `localhost`, port 1563 (implicit TLS), as `alice`.

## Documentation

The [**gonn operators handbook**](docs/handbook/README.md) covers everything else:

- [Concepts](docs/handbook/01-concepts.md), [planning](docs/handbook/02-planning.md), [installing](docs/handbook/03-installing.md), and [TLS certificates](docs/handbook/04-tls.md)
- [Configuration](docs/handbook/05-configuration.md), [storage](docs/handbook/06-storage.md), and [newsgroups](docs/handbook/07-groups.md)
- [Adding peers](docs/handbook/08-peers.md) and [subscriptions](docs/handbook/09-subscriptions.md)
- [Reader accounts](docs/handbook/10-readers.md)
- [Monitoring](docs/handbook/11-monitoring.md), [maintenance](docs/handbook/12-maintenance.md), [backup](docs/handbook/13-backup-and-recovery.md), [performance](docs/handbook/14-performance.md), [security](docs/handbook/15-security.md), [upgrading](docs/handbook/16-upgrading.md), and [troubleshooting](docs/handbook/17-troubleshooting.md)

Handouts to give other people:

- for peer administrators: [peering request](docs/handouts/peers/peering-request.md), [feed subscription](docs/handouts/peers/feed-subscription.md), [ending a peering](docs/handouts/peers/depeering.md);
- for readers: [getting started](docs/handouts/readers/getting-started.md), [posting](docs/handouts/readers/posting.md), [cancel and supersede](docs/handouts/readers/cancel-and-supersede.md);
- for moderators: [approving posts](docs/handouts/moderators/approving.md).

Reference: [commands](docs/reference/cli.md), [`site.yaml`](docs/reference/site-yaml.md), [`storage.yaml`](docs/reference/storage-yaml.md), [peer files](docs/reference/peer-files.md), [site directory](docs/reference/site-directory.md), [environment variables](docs/reference/environment.md), [metrics](docs/reference/metrics.md), [management API](docs/reference/management-api.md), [NNTP responses](docs/reference/nntp-responses.md), and the [glossary](docs/reference/glossary.md).

Examples: [systemd units](docs/examples/systemd/), [TLS renewal hooks](docs/examples/tls/), and [Prometheus configuration](docs/examples/prometheus/).

[docs/README.md](docs/README.md) is the index of the documentation, and lists what gonn does not have. Notes for people working on gonn are in [developer/](developer/).

## Building the subscription web app

The executable embeds the production build of the peer subscription app from `web/dist`. A vendored Go build uses those committed assets.

After changing the app source, regenerate and commit the production assets. The pinned toolchain was verified with Node.js 26.13.1.

```sh
cd web
npm ci
npm test
npm run build
cd ..
CGO_ENABLED=0 go build -mod=vendor -o gonn ./cmd/gonn
```
