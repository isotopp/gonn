# Review of `docs/` before it becomes public

All 47 files of `docs/` were read in full on 2026-12-17, as of `ef8243a`. The questions: does it hold a secret, a real name, or an address, host or machine of somebody; and does it help an attacker more than an operator?

**There is no secret and nothing that had to be fixed at once.** All names, addresses and passwords are examples, apart from a few public services. Four findings are doubtful, and the operator decides on them before T-06 merges. None of them was changed.

The pages also describe the limits of logins, what the logs show, what is stored in plain text, and what gonn does not check. Operators need that, and the source is public, so it stays.

## Doubtful findings

| | Where | What | Recommendation |
|---|---|---|---|
| D-1 | `handbook/14-performance.md`, lines 19, 41 and 50 | The measurements describe the operator's own machines: the laptop, and a server with its processor, system release and the models of both SSDs, and that other services use one of them. No name or address is given. | Keep the processor, the system and the kind of disk, without which the figures mean little. Drop the models of the SSDs and the remark about other services. |
| D-2 | `handbook/13-backup-and-recovery.md`, line 256; `handbook/14-performance.md`, lines 75, 79, 101 and 107 | The text names reports in `developer/`. Those are not served, but they are on GitHub, and some files there have real host names of the operator's home network, such as `developer/done/2026-12-16-reader-interface/reports/inn-comparison.md` and `developer/done/2026-12-13-protocol-conformance/inn-setup.md`. Of the files named, `reports/T-08.md` of the article store names the server, its volumes and mount points. | Leave out the pointer to `reports/T-08.md` in line 101; the figures are in the sentence. The others may stay. Whether `developer/` should keep the host names is a question of its own: they are public already, also in the history of the repository. |
| D-3 | `handbook/08-peers.md`, line 55; `handbook/13-backup-and-recovery.md`, lines 64 and 126 | Commands that write a peer's password, or a backup with passwords and the TLS key, with the usual file mode. On most systems other local users can then read the file. Nothing is revealed here, but an attacker gains from a site set up this way. | Put `umask 077` before these commands, as chapters 10 and 11 do. |
| D-4 | `handbook/11-monitoring.md`, lines 277 to 280; `handbook/15-security.md`, lines 114 to 123; `reference/environment.md`, line 204; `reference/site-yaml.md`, line 169 | Sample log lines from real runs show the number of threads of a machine and the time zone `+01:00`. | Leave them. They point to nobody. |

### Decided by the operator on 2026-12-17

D-1 and D-3 are done as recommended. Of D-2, the pointer to `reports/T-08.md` is gone and the rest stays; the question about `developer/` was not put yet. D-4 stays as it is, as recommended.

## File by file

Paths are below `docs/`.

| File | Found |
|---|---|
| `README.md` | nothing |
| `handbook/README.md` | nothing |
| `handbook/01-concepts.md` | nothing |
| `handbook/02-planning.md` | the reference figure names "a recent 18-core laptop"; harmless |
| `handbook/03-installing.md` | nothing |
| `handbook/04-tls.md` | links to Apache's manual and source; public |
| `handbook/05-configuration.md` | nothing |
| `handbook/06-storage.md` | nothing |
| `handbook/07-groups.md` | nothing |
| `handbook/08-peers.md` | line 55 is doubtful, see D-3 |
| `handbook/09-subscriptions.md` | nothing |
| `handbook/10-readers.md` | names the forwarding service `moderators.isc.org`, which is public. The account ID in line 338 is the made-up one of the tests |
| `handbook/11-monitoring.md` | lines 277 to 280 are doubtful, see D-4. The account ID in line 320 is made up |
| `handbook/12-maintenance.md` | nothing |
| `handbook/13-backup-and-recovery.md` | lines 64 and 126 are doubtful, see D-3; line 256, see D-2. The account ID in line 263 is made up |
| `handbook/14-performance.md` | lines 19, 41 and 50 are doubtful, see D-1; lines 75, 79, 101 and 107, see D-2 |
| `handbook/15-security.md` | lines 114 to 123 are doubtful, see D-4. The rest is what an operator must know; an attacker finds the same in the source |
| `handbook/16-upgrading.md` | lines 11 to 24 show the ID and time of a real commit, which is on no branch on GitHub; it reveals nothing |
| `handbook/17-troubleshooting.md` | nothing |
| `reference/cli.md` | nothing |
| `reference/environment.md` | line 204 is doubtful, see D-4 |
| `reference/glossary.md` | nothing |
| `reference/management-api.md` | nothing |
| `reference/metrics.md` | nothing |
| `reference/nntp-responses.md` | the account ID in lines 298 and 299 is made up |
| `reference/peer-files.md` | the verifiers are cut short |
| `reference/reader-api.md` | the password in line 111 is an example |
| `reference/site-directory.md` | lines 102 to 104 have address templates at `fido7.org`, `perl.org` and `moderators.isc.org`, as in INN's public list |
| `reference/site-yaml.md` | line 169 is doubtful, see D-4. Its account ID is made up |
| `reference/storage-yaml.md` | nothing |
| `handouts/moderators/approving.md` | the base64 block decodes to the example post shown below it |
| `handouts/peers/depeering.md` | nothing |
| `handouts/peers/feed-subscription.md` | nothing |
| `handouts/peers/peering-request.md` | nothing |
| `handouts/readers/cancel-and-supersede.md` | nothing |
| `handouts/readers/getting-started.md` | nothing |
| `handouts/readers/posting.md` | nothing |
| `examples/prometheus/alerts.yml` | nothing |
| `examples/prometheus/alerts_test.yml` | nothing |
| `examples/prometheus/blackbox.yml` | nothing |
| `examples/prometheus/scrape.yml` | nothing |
| `examples/proxy/apache.conf` | nothing |
| `examples/systemd/gonn-report.service` | nothing |
| `examples/systemd/gonn-report.timer` | nothing |
| `examples/systemd/gonn.service` | nothing |
| `examples/tls/certbot-deploy-hook` | nothing |
| `examples/tls/gonn-md-message` | nothing |
