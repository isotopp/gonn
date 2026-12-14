# Demo: operator interface

Run on 2026-12-14 on macOS from `epic/operator-interface` at `89b0a45`, the merge of `main` at `e5a9506`. The epic's last commit, `c2949b3`, changes only two tests, so gonn is the same as at `89b0a45`. Every step below gave the output shown. The confirmation prompts were answered through `expect`, since they ask only on a terminal; type the answers by hand when you follow along.

## Setup

Build gonn and make a scratch site. The site's default listeners are on unprivileged local ports (1564 and 1118), so no other setup is needed.

```sh
DEMO=$(mktemp -d)
go build -o "$DEMO/gonn" ./cmd/gonn
export PATH="$DEMO:$PATH" GONN_SITE="$DEMO/site"
gonn init
```

`GONN_SITE` points every command at the site, so none of the commands below need `--site` (US-05).

## 1. Where each setting comes from (US-01, US-02)

Start the daemon with one setting from a variable and one from a flag:

```sh
GONN_SYNC_INTERVAL=2s gonn serve --articles.max-bytes 500000 > "$DEMO/serve.out" 2> "$DEMO/serve.log" &
echo $! > "$DEMO/serve.pid"
gonn config show --sources | grep -E 'path-identity|max-bytes|crosspost|sync.interval|storage-interval'
```

```text
path-identity                           gonn            site.yaml
articles.max-bytes                      500000          flag
articles.crosspost-limit                5               site.yaml
sync.interval                           2s              env
metrics.storage-interval                1m0s            default
```

The startup log has the same in its `settings sources` line: `grep 'settings sources' "$DEMO/serve.log"`.

## 2. A command keeps the operator's comments (US-04)

```sh
perl -0pi -e 's/  crosspost-limit: 5\n/  # Our feed is noisy; keep crossposts short.\n  crosspost-limit: 5\n/' "$GONN_SITE/site.yaml"
gonn config set articles.crosspost-limit 3
grep -B1 crosspost-limit "$GONN_SITE/site.yaml"
```

```text
updated articles.crosspost-limit
  # Our feed is noisy; keep crossposts short.
  crosspost-limit: 3
```

`site.yaml` also shows every setting `init` left out as a commented default with its description (US-09), for instance the `sync:` section.

## 3. Reload names what needs a restart (US-03)

Uncomment `sync.interval` with a new value. The variable from step 1 overrides it, so reload says nothing about it:

```sh
perl -0pi -e 's/^# sync:/sync:/m; s/#   interval: 1s/  interval: 5s/' "$GONN_SITE/site.yaml"
gonn reload
```

```text
reloaded site configuration
```

Now change `sync.bytes`, which nothing overrides:

```sh
perl -0pi -e 's/#   bytes: 64MiB/  bytes: 32MiB/' "$GONN_SITE/site.yaml"
gonn reload
grep 'kept restart-only' "$DEMO/serve.log"
gonn config show --sources | grep sync.bytes
```

```text
reloaded site configuration
restart-only settings kept at their running value until the next start: sync.bytes
... WARN reload kept restart-only settings until the next start settings=sync.bytes
sync.bytes                              67108864        default
```

The running value stays until the next start, and `config show` reports that value, not the file's.

## 4. An old command path still works, and says where it moved (US-06)

```sh
gonn operator group add local.demo
```

```text
gonn: gonn operator group add is deprecated and goes in the next release; use gonn group add
local.demo
```

The warning goes to standard error, the output to standard output.

## 5. Removals ask on a terminal, and only there (US-08)

```sh
gonn group add local.keep
gonn group remove local.demo     # answer n
gonn group list
gonn group remove local.demo     # answer y
gonn group list
```

```text
Stop carrying group local.demo? [y/N] n
gonn: not confirmed; nothing changed          (exit 1)
local.demo	unmoderated
local.keep	unmoderated
Stop carrying group local.demo? [y/N] y
local.demo                                     (exit 0)
local.keep	unmoderated
```

Lines typed into `group apply` on a terminal ask after the last line (end it with Ctrl-D); answer `n`:

```text
remove local.keep
Apply these changes and remove 1 group: local.keep? [y/N] n
gonn: not confirmed; nothing changed          (exit 1)
```

From a pipe nothing asks, so scripts keep working:

```sh
gonn group add local.tmp
printf 'remove local.tmp\n' | gonn group apply
```

```text
applied 1 changes: 0 added, 1 removed, 0 moderation set
```

`--yes` skips every question.

## 6. JSON output (US-07)

```sh
gonn group list --output json
gonn stats --output json | head -c 120
```

```text
{
  "groups": [
    {
      "name": "local.keep",
      "moderated": false
    }
  ]
}
{
  "listeners": {
    "transit_implicit_tls": "127.0.0.1:1564",
    "transit_starttls": "127.0.0.1:1118",
...
```

A command without JSON output refuses the flag as a usage error, the next step's first line.

## 7. Exit codes (US-06)

```sh
gonn version --output json; echo "exit $?"
gonn group remove no.such.group --yes; echo "exit $?"
gonn --site /nonexistent stats; echo "exit $?"
```

```text
exit 2        usage: version has no JSON output
exit 1        failed: the daemon refused the request
gonn: find the running site in /nonexistent (from --site): open /nonexistent/.control-address: no such file or directory
exit 3        unreachable: no daemon runs for that site
```

## Cleanup

```sh
kill "$(cat "$DEMO/serve.pid")"
rm -rf "$DEMO"
unset GONN_SITE
```

## Results

All seven steps gave the output above. `peer remove` and `storage buffer drain` ask the same way with their own counts. They need a peer with queued articles and a buffer with articles, so this demo leaves them out; `TestConfirmation` covers them.
