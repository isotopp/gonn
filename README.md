# gonn

gonn is a Usenet news server in the INN tradition, in one executable. It exchanges articles with peers over NNTP, stores them in cyclic buffers, serves them to newsreaders, and lets peers manage their own feeds over HTTPS. It runs on Linux and macOS.

## Quick start

You need Go 1.27.5 or newer. Build gonn, then tell the shell where to find it and where the site lives, so that no command needs `--site`:

```sh
make build
export PATH="$PWD:$PATH" GONN_SITE="$PWD/news"
```

Create the site and start it:

```sh
gonn init
gonn serve 2>news/serve.log &
```

When it prints `ready`, name the site, add a group, and let a reader in. The last command asks for a password:

```sh
gonn config set path-identity news.example.net
gonn group add local.test
gonn config set reader.enabled true
gonn reader add alice --groups 'local.*'
```

Now read and post in `local.test` with a newsreader: server `localhost`, port 1563 with TLS, account `alice`. The certificate is self-signed, so the newsreader asks you to accept it. Nothing is reachable from other machines yet.

`gonn stats` shows what the site does, `gonn --help` lists the commands, and `kill %1` stops the site. To start over, stop it and delete `news/`.

## Documentation

- The [**operators handbook**](docs/handbook/README.md) takes you from here to a site that exchanges news with peers, and through looking after it.
- The [documentation index](docs/README.md) finds a page by task. It has the reference, the handouts for peers, readers and moderators, example files, and the list of what gonn does not have.

## Working on gonn

`make help` lists the targets. Run `make check` before a merge. There is no CI, so also run `make vulncheck` before a release and after changing dependencies or the Go version; it needs network access. Plans, reviews and decisions are in [developer/](developer/), open work in [future-work.md](developer/future-work.md).

The executable embeds the peers' web app from `web/dist`, which is committed. After changing the app, run `make web-test` and `make web`, commit `web/dist`, and build again. This needs Node.js; the pinned toolchain was verified with 26.13.1.
