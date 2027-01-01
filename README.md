# gonn

gonn is a Usenet news server in the INN tradition, in one executable. It exchanges articles with peers over NNTP, stores them in cyclic buffers, serves them to newsreaders, creates and removes groups by signed control messages, and lets peers manage their own feeds over HTTPS. It runs on Linux and macOS, and builds on [NetBSD](docs/handbook/03-installing.md#netbsd), where nobody tests it.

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

Now read and post as `alice`, for example with tin:

```sh
TIN_HOMEDIR="$GONN_SITE" tin -r -g localhost -p 1563 -k -A local.test
```

tin suggests your own login name: clear it with Ctrl-U, type `alice`, then the password. In the list of groups, `w` writes a post. To see it, quit tin with `q`, start it again, and open the group with Return. `-k` uses TLS and accepts the self-signed certificate, and `TIN_HOMEDIR` keeps tin's files in `news/`, away from your own.

Some builds of tin have no TLS, among them Homebrew's; they answer `Option not enabled`. gonn lets readers in only over TLS, so put `ncat` (from nmap) in between:

```sh
ncat -lk 127.0.0.1 1190 --sh-exec 'ncat --ssl localhost 1563' &
TIN_HOMEDIR="$GONN_SITE" tin -r -g localhost -p 1190 -A local.test
```

Any other newsreader works too: server `localhost`, port 1563 with TLS. Peers use the same port; a newsreader tells gonn it is one by sending `MODE READER`, as tin, Thunderbird, slrn and Pan do on their own. Nothing is reachable from other machines yet.

`gonn stats` shows what the site does, `gonn --help` lists the commands, and `kill %1` stops the site (and `kill %2` stops `ncat`). To start over, stop it and delete `news/`.

## Documentation

- The [**operators handbook**](docs/handbook/README.md) takes you from here to a site that exchanges news with peers, and through looking after it.
- A running site shows the same pages in the browser at `/handbooks/operator/`, once `web.enabled` is on.
- The [handbook for peers](docs/peer/README.md) is for the administrators of the sites you feed. A running site shows it at `/handbooks/peer/`.
- The [handbook for readers](docs/reader/README.md) is for the people with a reader account. A running site shows it at `/handbooks/reader/`.
- The [documentation index](docs/README.md) finds a page by task. It has the reference, the handouts for peers, readers and moderators, example files, and the list of what gonn does not have.

## Working on gonn

`make help` lists the targets. GitHub runs `make check` and `make web-test` on Linux for each pull request and each push to `main`; run them yourself before a merge, above all on macOS. Nothing runs `make vulncheck` for you: do it before a release and after changing dependencies or the Go version; it needs network access. Releases are git tags; [chapter 16](docs/handbook/16-upgrading.md#version-numbers) has the numbering and how to make one. Plans, reviews and decisions are in [developer/](developer/), open work in [future-work.md](developer/future-work.md).

The executable embeds the web apps from `web/dist`, which is committed. `web/peers` is the peers' subscription app, `web/readers` the newsreader and `web/admin` the admin app; each has its own build. `web/shared` is what the last two both need. After changing one, run `make web-test` and `make web`, commit `web/dist`, and build again. This needs Node.js; the pinned toolchain was verified with 26.13.1.

The pages of `docs/` need no step of their own: gonn makes the web pages from the Markdown when it starts.
