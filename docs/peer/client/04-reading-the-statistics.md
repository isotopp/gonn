# Reading the statistics

A program can read what the [statistics in the app](../05-your-statistics.md) show, for example to warn you when articles wait for a long time. The address ends with `statistics` instead of `subscription`, and you can only read there:

```sh
curl --fail-with-body --max-time 120 --netrc-file login.netrc --cacert news.example.net.pem \
    'https://news.example.net:8443/peers/api/v1/downstream.example.com/statistics?period=hour'
```

`period` is `hour`, `day`, `week` or `quarter`, which is 90 days. Without it you get the day. The [reference](../../reference/management-api.md#get-peersapiv1peerstatistics) lists all fields.

Each number is an object with `now`, the present, and `values`, the past:

```json
{"now": 17, "values": [12, null, 15]}
```

- **Your own numbers are in `peer`, and those of the whole site in `site`.** `peer.outbound` is the feed from the site to you, and `peer.inbound` the one from you to the site. Either is `null` if there is no agreement for it.
- **`null` is not 0.** It means that the value is not known, or that there was nothing to measure. `values` is empty if there is no past.
- **Value number *i*, counted from 0, begins at `from` + *i* · `step`.** Both are in seconds, `from` since 1970.

This prints a line if more than 1,000 articles wait for you:

```sh
curl --fail-with-body --max-time 120 --silent --show-error \
    --netrc-file login.netrc --cacert news.example.net.pem \
    'https://news.example.net:8443/peers/api/v1/downstream.example.com/statistics?period=hour' |
python3 -c '
import json, sys
feed = json.load(sys.stdin)["peer"]["outbound"]
waiting = feed and feed["waiting"]["now"]
if waiting is not None and waiting > 1000:
    print(f"{waiting} articles wait at news.example.net")
'
```

**Do not ask more often than every few minutes.** The site has a new value once a minute, and each call costs it a password check. For the rest, the rules in [Errors](03-errors.md) hold here too, above all to [never repeat a `401`](03-errors.md#never-repeat-a-401).
