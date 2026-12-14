# Test review: demo

The epic changes the tests, not gonn's behaviour, with one exception an operator sees: reader posts waiting for a sync round are counted (`sync round waiting` in `gonn stats`, `gonn_sync_round_waiting` on `/metrics`; T-03, kept as a feature by operator decision). The second part shows the developer-facing result, the faster test runs.

Start from `main` after the merge of this epic (tested at `c315245` on the integration branch), on macOS or Linux, with Go from `go.mod` and, for `make test-race` on Linux, a C compiler.

```bash
DEMO=$(mktemp -d)
make build BINARY=$DEMO/gonn
cd $DEMO
```

## 1. Reader posts waiting for a sync round

```bash
./gonn --site site init
./gonn --site site serve > serve.log 2>&1 &
./gonn --site site stats | grep '^sync round'
```

Expected:

```text
sync rounds: 0
sync round waiting: 0
sync round p50: none
sync round p99: none
```

The same in JSON:

```bash
./gonn --site site stats --output json | grep sync_round_waiting
```

Expected: `"sync_round_waiting": 0,`

On `/metrics`, after turning the plain metrics listener on (port 19564 to stay off a running gonn's default):

```bash
./gonn --site site config set metrics.address 127.0.0.1:19564
./gonn --site site config set metrics.enabled true
./gonn --site site reload
curl -s http://127.0.0.1:19564/metrics | grep gonn_sync_round_waiting
```

Expected:

```text
# HELP gonn_sync_round_waiting Reader posts waiting for a sync round that has not started yet.
# TYPE gonn_sync_round_waiting gauge
gonn_sync_round_waiting 0
```

A nonzero value for a moment is normal while posts wait for their round; one that stays above zero means rounds are slow or stalled (see `sync round p99` and `docs/reference/metrics.md`).

## 2. The test runs

From the repository root, on a machine where nothing else runs tests:

```bash
make help | grep '^  test'
time make check
time make test-race
```

Expected: the help gives each target's time on an Apple M5 Max; `make check` passes in about 40–55 s and `make test-race` in about 4.5 minutes there (57 minutes before the epic). On Linux with a tmpfs `/tmp`, set `TMPDIR` to a directory on disk first.

## Cleanup

```bash
kill $(pgrep -f "gonn --site site serve")
cd / && rm -rf "$DEMO"
```

## Results

Part 1 run on macOS (Apple M5 Max) at `c315245`, 2026-12-14: every expected output matched. Part 2: the times are T-11's and T-12's measurements on macOS and T-13's on Linux (ext4 and XFS); see those reports.
