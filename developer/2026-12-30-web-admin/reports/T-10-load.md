# T-10: Load

Measured on 2026-12-30, on a Mac with an Apple M5 Max that was otherwise idle. The old version is v0.8.0 (`bc1be02f`), and not the start of this epic, since the spam filter came between. The new one has all four epics of the web admin interface. The history of metrics runs in it whenever the web is on.

## `make load ARTICLES=1500000 TEXT=1 GROUPS=500`, one run each

| | Articles/s | Against v0.8.0 | CPU time | Memory at most |
|---|---|---|---|---|
| v0.8.0 | 83,054 | | 121.7 s | 869 MB |
| New | 79,201 | -4.6 % | 126.2 s | 798 MB |
| New, `ADMINS=1`: a browser on the overview | 81,172 | -2.3 % | 126.1 s | 919 MB |
| New, `ADMINS=1 TRIES=1`: also `gonn spam rule try` | 81,082 | -2.4 % | 126.1 s | 830 MB |

The run without a browser was slower than the two with one, so a single run is off by at least 2 %. A try looked at 322,703 articles meanwhile. The operator accepted these numbers, so there were no more rounds.

## `make relay-load ARTICLES=400000 TEXT=1 GROUPS=500`, by turns

| | Relayed, articles/s |
|---|---|
| v0.8.0 | 36,383 and 40,067 |
| New | 39,684 and 39,077 |

No loss is to be seen. With 1,500,000 articles the run of v0.8.0 failed. Why was not looked into, and the new version did not get that far, so the numbers above have fewer articles.
