# gonn user stories

## Problem statement

A Usenet site operator wants a Go replacement for INN that exchanges articles with existing servers, serves authenticated newsreaders, and eventually accepts posts. The operator installs a single binary, configures it with YAML, and manages the running site locally. Downstream peers manage their feed subscriptions through an authenticated REST API and a bundled TypeScript app.

Delivery proceeds in three stages: transit relay, authenticated NNRP reading, then NNRP posting. The transit stage first proves relay with operator-managed subscriptions. It is complete when peers can also manage those subscriptions through REST and the app.

The operator approved this story set on 2026-11-29. Story IDs are stable within this epic. See the [epic glossary](GLOSSARY.md) and [ordered future work](../../future-work.md).

## Out of scope

- INN disk, configuration, and tool compatibility, including a migration of existing state. The wire boundary is encrypted, authenticated NNTP.
- Binary-group workloads, Gup email or script compatibility, `MODE ADMIN`, and compatibility with unencrypted operation.
- Hosted identity providers, production certificate acquisition, and cluster deployment.
- Automated load and newsreader interoperability tests. The operator runs the load smoke test and exercises tin manually for the reader release. Clean Express and Thunderbird interoperability checks are deferred.

## Definition of done

An accepted story meets its criteria through the relevant public interface and works in the stage's integrated service. The completion evidence below describes behavior to verify. Detailed test cases and ticket dependencies follow approval of the whole story set.

The transit integration exercises encrypted transfer with a stock INN fixture through a TLS tunnel on the INN side, in both directions. Functional evidence covers the NNTP, administrative CLI, and REST boundaries. The bundled app uses Vite and Vitest. Reader client verification and performance verification remain manual.

## Stage 1 · Transit relay

### US-01 · Bootstrap and run a site

As an operator, I can initialize and run a site using one gonn executable.

**Acceptance criteria**

- `gonn init` generates YAML, initializes a single preallocated 1 GiB default cycbuff, and sets up self-signed TLS credentials by default. It also accepts an existing PEM certificate chain and private key.
- `gonn serve` runs on one Linux host with local SSD storage. Storage and identity data may use separate files. The deployment requires one installed executable, including the web assets.
- The site can configure transit and NNRP as separate services. Relay operates with NNRP disabled.

**Completion evidence.** Bootstrap a clean site, start it, and exercise an authenticated transit exchange. Run the same setup with an externally supplied TLS pair.

### US-02 · Authenticate transit over TLS

As a peer operator, I can exchange articles over a connection that authenticates my feed identity and protects its credentials.

**Acceptance criteria**

- Support implicit TLS and mandatory STARTTLS. A pre-TLS session may negotiate transport, discover capabilities, or close. Credentials and article operations require TLS, and article operations also require authentication.
- Support `AUTHINFO USER/PASS` over TLS. Outbound connections verify the remote server identity and authenticate to the peer. Incoming and outgoing feed agreements are independently configured.
- Require an authenticated feed identity. The initial deployment uses passwords. The stock INN interoperability fixture may terminate TLS in a tunnel on the INN side.

**Completion evidence.** Exchange articles with the INN fixture in both directions. Verify that plaintext credentials and article commands before authentication are refused.

### US-03 · Transfer articles with streaming or IHAVE

As a peer operator, I can send and receive articles through ordinary NNTP feed commands.

**Acceptance criteria**

- Support streaming with `CHECK` and `TAKETHIS` plus `IHAVE` in both directions. Outbound delivery can fall back to `IHAVE`.
- Distinguish a refused offer, a rejection after transfer, and a temporary deferral. A receiving peer can settle delivery independently of all other destinations.
- Identify duplicates by Message-ID. Use `Path` for loop suppression, including avoiding delivery back to the source or to a destination already in the path.

**Completion evidence.** Transfer an article through both paths, reoffer it, and exercise a downstream deferral while another downstream receives it.

### US-04 · Admit articles for carried groups

As an operator, I can relay articles belonging to the site's configured group set.

**Acceptance criteria**

- Accept a conforming article when at least one group in its `Newsgroups` set is carried. Preserve the complete crosspost and MIME content. Receiving an ordinary article does not create new groups.
- Default the maximum article size to 128 KiB. Apply the configured history-window duration as the arrival age cutoff, measured from validated `Injection-Date` or `Date` when absent. The oldest row in history does not define the cutoff.
- Preserve the `Distribution` header and leave it out of routing decisions. Apply the same rules to names under `local.*` as to any other group.

**Completion evidence.** Accept a carried/uncarried crosspost, reject an article with no carried group and articles outside the configured size or age bounds, and relay a MIME article carrying `Distribution`.

### US-05 · Store article bytes once

As an operator, I can retain articles in bounded cyclic storage with independently mutable metadata.

**Acceptance criteria**

- Provide CNFS-style cyclic buffers and `trash` using gonn's own formats. Strip NNTP framing from the article bytes and write each retained crosspost once. Preserve the stored bytes for that record's lifetime.
- Relay the original body and unchanged headers byte-for-byte, with the required `Path` update and separate handling for site-local `Xref`. Relaying leaves MIME, article encoding, and cancellation authentication headers intact.
- Use SQLite for the exact Message-ID, storage token, complete parsed group set and memberships, arrival and posting timestamps, and cached values from `From`, `Date`, `Subject`, and `Newsgroups`. Cache up to 512 bytes per header value and extract a parsed `Expires` date when present. Per-header hashes are unnecessary.
- A storage token identifies one record across wraparound. A token already stale when checked must fail lookup. The in-flight read/overwrite race after that check is accepted, with no reader pin or writer wait.

**Completion evidence.** Compare a relayed MIME body and its untouched headers with the input. Wrap a small cycbuff and show that a stale token cannot resolve to the replacement article. Verify routing for a crosspost whose relevant group lies beyond the cached prefix.

### US-06 · Select cyclic storage or trash

As an operator, I can assign articles to a cycbuff or discard them through storage rules.

**Acceptance criteria**

- Evaluate storage rules in configuration order and use the first match. One rule selects the destination for an entire crosspost. The final catch-all initially points to the default cycbuff and can explicitly select `trash`.
- A trash match is accepted and remembered in history, with no recoverable body, reader listing, or outbound queue entry.

**Completion evidence.** Send a crosspost matching two rules and verify first-match selection through operator-visible storage statistics. Send and reoffer a trash article, verify duplicate handling, and check that no downstream receives it.

### US-07 · Change buffer allocation through the daemon

As an operator, I can add, replace, and retire cycbuffs through the operator interface.

**Acceptance criteria**

- Interpret storage capacity inputs using binary units and display the canonical binary suffix. Accept the CLI aliases defined below.
- Create and preallocate new buffers before activating rules that refer to them. If allocation fails, the running storage configuration remains active.
- Retire a buffer from writes while leaving its existing articles readable. Remove the buffer and delete its file only once no article refers to it.
- Provide a cycbuff list command that shows the articles in a selected buffer and when each crosses the configured posting-age boundary. Provide a drain command that marks all articles in the selected buffer expired.
- Resize by creating a replacement and retiring the old buffer. Existing articles continue to use their original tokens while retained.

**Completion evidence.** Activate a replacement buffer and list the old buffer's articles and their age deadlines. Verify that new writes use the replacement and that old articles remain readable until expiry or an explicit drain. Show that an allocation failure preserves the prior configuration and that a retired buffer can be removed only after its references clear.

### US-08 · Resume relay after interruption

As an operator, I can restart a stopped or abruptly interrupted server and resume useful work quickly.

**Acceptance criteria**

- Retained bodies, history, and queues are resumable. Recovery examines the active write regions and queue tails without a full retained-spool scan.
- Transit is best effort. A sudden interruption can lose roughly a second of recently accepted work under normal load, and history may still remember an ID whose body was lost.
- A completed YAML replacement is read by its final filename. Startup ignores orphan temporary files and may remove them. It does not reconcile revisions across complete files.

**Completion evidence.** Abruptly stop a fixture with articles and queue entries, restart it, and verify that it accepts fresh traffic and delivers surviving work. Demonstrate the allowed recent gap and verify that a temporary YAML file cannot become active.

### US-09 · Queue and resume downstream delivery

As a downstream operator, I can receive the most recent available work after an outage without blocking other peers.

**Acceptance criteria**

- Queue Message-IDs per destination, once per selected peer. Selection uses the effective subscription at enqueue time. Ordinary subscription changes neither re-evaluate existing work nor queue older articles.
- Each queue has a configurable time window, defaulting to 7 days, and drops oldest work as necessary. Send eligible work newest first and resolve each ID to a body at send time. A missing body is skipped.
- Temporary failures are eligible for retry within the queue window. An outage and expired work on one peer leave the others free to progress.
- A subscription matches a crosspost when any group in the full `Newsgroups` set matches. For `comp.*,kiel.*,!comp.test`, both `comp.test,comp.lang.go` and `kiel.shitposts,comp.test` qualify.
- Subscription patterns select no groups by default. Evaluate matching patterns from least to most specific by dot-separated group components. A more specific match can override a broader exclusion, and denial wins at equal specificity. For `comp.*,!comp.lang.*,comp.lang.ruby`, the Ruby group qualifies and other `comp.lang.*` groups remain excluded.

**Completion evidence.** Simulate an outage longer than the queue window and verify reverse-arrival delivery of the remaining bodies. Include an overwritten body and a subscription edit after enqueue while another peer continues receiving.

### US-10 · Sweep stale metadata independently of the spool

As an operator, I can run expiry on a schedule or on demand while preserving the duplicate-suppression window.

**Acceptance criteria**

- Cycbuffs expire bodies on wraparound. Explicit withdrawal can mark a body unavailable ahead of wraparound. Routine expiry removes stale group index entries and queue work, and prunes eligible history.
- Keep history while its body is available. If a body is gone, retain its Message-ID until the same posting-age cutoff would reject a fresh offer. The configurable history window defaults to 90 days and uses the validated posting timestamp.
- In retired buffers, an article becomes eligible for expiry when its posting age reaches the configured boundary. Active buffers continue to self-expire on wraparound. Parse and store `Expires` for future policy.
- Schedule maintenance daily at 03:14 server-local time by default. Operators can also trigger an expiry run.

**Completion evidence.** Overwrite an article and run maintenance. Verify stale index cleanup, duplicate refusal within the history window, and rejection by age after the history entry is pruned. Verify a retired buffer's articles expire after crossing the posting-age boundary and that the schedule uses server-local time.

### US-11 · Review group control messages

As an operator, I can review and apply received changes to the group catalogue.

**Acceptance criteria**

- Inspect `newgroup` and `rmgroup` received through carried groups. A proposal can name a group the site does not yet carry. Put a change in review when the requested state differs from the local state.
- Expose list, ignore, and approve through `gonn operator controlmsg`. Approval changes the local catalogue. Group removal stops new filing into that group and removes it from reader listings once NNRP exists. Shared bodies keep their ordinary retention.
- Relay the control article under the normal transit rules. Group catalogue changes require manual approval.

**Completion evidence.** Receive a proposal for a new group through an existing admin group. Verify no change before approval, then approve one proposal and ignore another.

### US-12 · Apply cancel and supersede policy

As an operator, I can use INN-compatible `auth` behavior to apply cancels and supersedes automatically.

**Acceptance criteria**

- Apply ordinary transit admission to the incoming cancel or superseding article. File an admitted replacement under its own Message-ID and make it available for retrieval and relay under the ordinary rules, regardless of the withdrawal outcome. Acknowledge an accepted transfer with `239 <message-id>` for `TAKETHIS` or `235` for `IHAVE`. [RFC 4644 §2.5](https://www.rfc-editor.org/rfc/rfc4644.html#section-2.5), [RFC 3977 §6.3.2](https://www.rfc-editor.org/rfc/rfc3977.html#section-6.3.2)
- Read the target Message-ID from `Control: cancel` or `Supersedes` and try to retrieve the target's headers. If the headers are unavailable, discard the withdrawal request without queuing it or recording a history entry for the target. Process any later arrival of the target under ordinary admission rules.
- If the target's headers are available and contain no `Cancel-Lock`, withdraw the target regardless of whether the `Newsgroups` sets match. If the target has a `Cancel-Lock`, withdraw it when any supplied `Cancel-Key` matches any target lock. Leave the target available if the key is missing or none matches.
- A successful withdrawal expires the whole target article immediately for retrieval and outgoing delivery. Physical bytes remain subject to the cycbuff lifecycle.

**Completion evidence.** Exercise withdrawal of an unlocked target whose group set differs, and a locked target with multiple locks where one key matches. Repeat with a missing key and a nonmatching key and verify that the target stays available. Send a cancel and a superseding article before their respective targets, then verify that both targets are admitted and remain available when they arrive. Exercise a target whose history entry survives but whose headers are unavailable. Verify that an otherwise admissible replacement receives a successful NNTP reply and is available by its own Message-ID for retrieval and relay whether the target is withdrawn, left available, or missing. Verify that a replacement that fails ordinary admission leaves the target available.

### US-13 · Administer the running site locally

As an operator, I can manage the site and its peers from the installed executable.

**Acceptance criteria**

- Use a local Unix domain control socket protected by filesystem permissions. The daemon owns live changes and decides when a change requires pausing or reloading. `gonn init` is the offline bootstrap exception.
- Provide `gonn operator` for global configuration, the group catalogue, pending group controls, and expiry. Provide `gonn storage` for cycbuff and storage-rule management. Provide `gonn peer` for peer configuration and feed accounts, and `gonn user` for NNRP accounts. Use `gonn reload` and `gonn stats` as top-level commands.
- Support hand-edited YAML via `gonn reload`. Document the daemon's commands as the normal way to make changes.
- Replace individual YAML files by writing a uniquely named temporary file in the destination directory and renaming it into place through a shared helper.

**Completion evidence.** Manage and reload a running site through the CLI, verify socket permissions and valid hand-edit activation, and show that a failed reload leaves the prior configuration active.

### US-14 · Pause, purge, and inspect a peer

As an operator, I can stop a peer, inspect its delivery state, and deliberately clear pending work.

**Acceptance criteria**

- Pause and resume accept `inbound`, `outbound`, or `all`, with `all` the default. Stop new work in the paused direction. An article already in transfer may finish within its deadline before the session closes.
- An outbound pause preserves queued IDs. An explicit purge discards queued work. `gonn peer status` shows directional pause state and outbound queue size.

**Completion evidence.** Pause one direction on a bidirectional peer, let an active article finish, verify that the other direction progresses, then purge and resume outbound delivery.

### US-15 · Reload site certificates

As an operator, I can reuse an existing TLS certificate and rotate it without reinstalling gonn.

**Acceptance criteria**

- Read certificates and keys from configured paths, including a fixed gonn-readable location populated by an Apache `mod_md` installed-event hook.
- Reload the pair on `gonn reload` and check it from disk at least daily. A replacement pair applies to new connections when valid.
- Document a `mod_md` setup showing the initial copy and the renewal hook that refreshes the files.

**Completion evidence.** Replace a valid fixture pair and verify the new certificate on subsequent TLS connections after both reload paths. Review the installation example against an Apache `mod_md` site layout.

### US-16 · Provision subscription-management accounts

As an operator, I can give a downstream peer access to its own subscription.

**Acceptance criteria**

- Allow the primary transit username/password to authenticate to the peer's subscription API. Also allow dedicated human credentials scoped to the same peer. These additional credentials grant subscription management through the API and app, with no transit or NNRP access.
- Manage dedicated accounts through `gonn peer user add <peer> <username>` and related commands. Store inbound credential verifiers in the peer's identity YAML.
- The API uses HTTP Basic authentication over HTTPS. Both credential kinds work with the same calls from a browser, curl, or a custom client.

**Completion evidence.** Authenticate with each credential type over HTTPS. Verify that a different peer's subscription is inaccessible and that a dedicated subscription account cannot authenticate for transit.

### US-17 · Edit a subscription through REST

As a downstream peer, I can view and update my requested subscription within the operator's limits.

**Acceptance criteria**

- Maintain a directory per peer containing admin subscription limits, the peer's requested subscription, the effective configuration, and identity YAML. The effective subscription is the intersection of permitted and requested groups. Routing uses the effective configuration.
- Recompute the effective configuration when a subscription or its limits change. Preserve the peer's request so expanding the limits can make previously requested groups effective for new arrivals.
- Use strong ETags and require `If-Match` when updating the subscription. A stale write fails without replacing the current file. YAML files use no explicit serial. Serialize the precondition check and write in the daemon.
- If an update is interrupted, each complete file stands on its own. Routing uses the last complete effective file. Orphan temporary files are ignored, and startup does not attempt reconciliation.

**Completion evidence.** Use a direct REST client to read and edit a subscription, attempt a stale concurrent edit, widen the operator's limits, and confirm the resulting changes on subsequent NNTP arrivals.

### US-18 · Edit a subscription in the bundled app

As a downstream peer operator, I can manage my subscription from a browser.

**Acceptance criteria**

- Serve a bundled TypeScript app built with Vite. The initial app lets a peer authenticate, view its subscription, and submit edits using the documented REST interface.
- A stale edit is reported to the user with a way to reload the current subscription. The first release needs no group-coverage explorer.

**Completion evidence.** Save edits through the app and observe the same state through REST. Use Vitest for the app's save and conflict behavior.

## Stage 2 · Authenticated NNRP

### US-19 · Enable reader service and manage reader access

As an operator, I can expose a separately configured, authenticated NNRP service to readers.

**Acceptance criteria**

- Allow NNRP to be disabled globally and for individual accounts. Authenticate over TLS using separately managed NNRP credentials.
- Grant each reader group patterns that govern discovery and retrieval. A reader with `comp.*` access can discover and select matching carried groups. Transit peer and feed-management identities confer no NNRP access.
- Readers use the retained article store and their client-local subscription state. They have no outbound delivery queues.

**Completion evidence.** Manually sign in with the target readers, inspect a restricted catalogue, and verify that disabled accounts and peer credentials cannot read.

### US-20 · Discover and browse retained articles

As a reader, I can discover carried groups and browse articles already retained when NNRP is enabled.

**Acceptance criteria**

- Use the entire retained article set, including articles received during transit-only operation. Maintain a group index mapping stable article numbers to Message-IDs. Assign increasing per-group numbers in local arrival order and preserve them across restart and expiry.
- Return group counts and watermarks and serve listings and overview in article-number order. Numbers keep their gaps after expiry.
- Stale overview can temporarily list a body that has already been overwritten. A later retrieval can fail and maintenance clears stale entries.

**Completion evidence.** In the manual reader smoke test, browse a group containing articles from before NNRP was enabled. Compare a crosspost's group-specific numbers and observe behavior after an expiry or overwrite.

### US-21 · Retrieve a crosspost under group access rules

As a reader, I can retrieve an article through a permitted group or by Message-ID when at least one of its filed groups is permitted.

**Acceptance criteria**

- Apply the same group policy to overview, numeric lookups, and direct Message-ID retrieval. A direct lookup cannot expose an article filed only in groups outside the reader's access.
- Return the complete crosspost, including its original `Newsgroups` header, when any filed group grants access. Use site-local group/number information where appropriate for `Xref`.
- Report withdrawn or overwritten articles as unavailable on retrieval.

**Completion evidence.** In the manual reader smoke test, retrieve a crosspost from a permitted group and by Message-ID, then check that a wholly inaccessible article cannot be retrieved by either route.

## Stage 3 · NNRP posting

### US-22 · Inject a post through NNRP

As an authenticated reader, I can submit an article through the reading service and have eligible downstreams receive it.

**Acceptance criteria**

- Use the reader's group patterns for posting as well as reading. Require access and posting eligibility for every destination and reject the full submission if any destination fails.
- Enforce a configurable `crosspost-limit` on the number of groups, with a default of 5. Reject crossposts that include a moderated group. Submission to moderated groups is deferred beyond the initial posting milestone.
- Accept MIME content, complete the required injection headers, and feed the article through the same history, storage, and routing path as received articles. A crosspost shares a single body and Message-ID, with its own number in each local group.

**Completion evidence.** Post through an existing newsreader, browse the stored crosspost, and verify one delivery to an eligible downstream. Exercise a denied destination, a moderated crosspost, and an over-limit submission.

### US-23 · Withdraw or replace my own post

Deferred from the scheduled posting release. T-31, T-31B, and T-31C retain the future ownership and lock requirements.

As an authenticated poster, I can use NNRP to cancel or supersede an article I posted through this site.

**Acceptance criteria**

- On local injection, generate gonn's RFC 8315 Cancel-Lock and preserve any locks supplied by the posting agent. Associate withdrawal metadata with the article's Message-ID and the authenticated account.
- On a qualifying cancel or supersede through NNRP, generate a matching Cancel-Key for the original article after authenticating the same owner. Apply the `auth` withdrawal rules from US-12. Generate the replacement's new Cancel-Lock from its own Message-ID.
- Keep the metadata needed to authenticate the owner and generate a Cancel-Key under a separate configurable retention window, defaulting to 30 days. An owner can submit a withdrawal after the body expires while the necessary metadata remains. Apply the withdrawal to the target locally only when its headers are retrievable.

**Completion evidence.** Post with a client-provided lock, withdraw the article using gonn's independent key, and attempt the same action as another account. Verify that an eligible owner can submit a request after the body expires and that gonn discards the withdrawal locally when the target's headers are unavailable.

## NOTES

- The sizing assumption is text hierarchies with full MIME articles, about 10,000 newsgroups in 100 hierarchies, several hundred GiB of incoming text per day, 12–24 transit peers, and several hundred readers. The 1 GiB initial cycbuff is a bootstrap allocation. The operator configures production capacity and runs the load smoke test.
- Wire references are [NNTP](https://www.rfc-editor.org/rfc/rfc3977.html), [TLS for NNTP](https://www.rfc-editor.org/rfc/rfc8143.html), [NNTP authentication](https://www.rfc-editor.org/rfc/rfc4643.html), [streaming feeds](https://www.rfc-editor.org/rfc/rfc4644.html), [Netnews article format](https://www.rfc-editor.org/rfc/rfc5536.html), [Netnews architecture](https://www.rfc-editor.org/rfc/rfc5537.html), and [Cancel-Lock](https://www.rfc-editor.org/rfc/rfc8315.html).
- Treat ignoring `Distribution` as an explicit site policy that differs from RFC 5537 §3.6. Verify `Supersedes` admission and local withdrawal against the INN fixture in `auth` mode.
- INN's cyclic storage and metadata expiry behavior is reference material for the gonn lifecycle. See [INN storage methods](https://www.eyrie.org/~eagle/software/inn/docs/storage.conf.html#STORAGE-METHODS) and [INN expiry policy](https://www.eyrie.org/~eagle/software/inn/docs-2.7/expire.ctl.html).
- Use the [future-work list](../../future-work.md) for deferred capabilities.

## OPEN QUESTIONS

None at story approval.

## CLI

Command shapes for US-07, US-10, US-13, and US-14. These commands go through the local control socket.

### Cycbuffs and storage rules

Use binary units for capacities in configuration, commands, and output. Display `KiB`, `MiB`, and `GiB`. On input, `K`, `KB`, and `KiB` all mean 1,024 bytes. Likewise, `M`, `MB`, and `MiB` mean 1,024² bytes, and `G`, `GB`, and `GiB` mean 1,024³ bytes.

| Command | Effect |
|---|---|
| `gonn storage buffer list` | Show each cycbuff's name, capacity, write state, and retained article count. |
| `gonn storage buffer list <name>` | List the selected buffer's articles by Message-ID, with the posting time and the date each crosses the configured posting-age boundary. An active buffer may overwrite a body earlier. |
| `gonn storage buffer add <name> --size <capacity>` | Add a named buffer to the proposed storage configuration. For example, `--size 1G`, `--size 1GB`, and `--size 1GiB` all allocate 1 GiB when synced. |
| `gonn storage rule list` | Show rules in first-match order and indicate edits awaiting sync. |
| `gonn storage rule set <name> --groups <patterns> --to <destination> [--before <rule>]` | Add or change a rule. The destination is a configured cycbuff name or `trash`. An existing rule keeps its position unless moved explicitly. A new rule goes before the final catch-all unless positioned explicitly. |
| `gonn storage rule remove <name>` | Remove a rule from the proposed configuration. A valid configuration retains its final catch-all. |
| `gonn storage sync` | Validate the proposed rules and preallocate new buffers before activating the configuration. Report failures and keep the active configuration in service. |
| `gonn storage buffer retire <name>` | Close the buffer to new writes after active rules have been redirected. Keep retained bodies readable until expiry or drain. |
| `gonn storage buffer drain <name>` | Mark all articles currently in the buffer expired and report how many were affected. Physical bytes follow the buffer lifecycle. |
| `gonn storage buffer remove <name>` | Remove a retired buffer and delete its file once article references have cleared. |
| `gonn operator expire` | Run the ordinary expiry and stale-reference cleanup immediately. |

To replace a buffer, add its replacement, point the relevant rules at it, sync, and retire the old buffer. Let scheduled expiry clear its references, or drain it and run expiry when the old articles can be discarded. Then remove the retired buffer.

### Peer queues

| Command | Effect |
|---|---|
| `gonn peer status <peer>` | Show the peer's pause state by direction and outbound queue size. |
| `gonn peer pause <peer> [inbound\|outbound\|all]` | Pause the selected direction, defaulting to `all`. An article in transfer may finish within its deadline. |
| `gonn peer resume <peer> [inbound\|outbound\|all]` | Resume the selected direction, defaulting to `all`. |
| `gonn peer purge <peer>` | Discard the IDs currently waiting in that peer's outbound queue and report the number removed. Feed subscriptions and stored articles are unaffected. |

Use `gonn peer pause <peer> outbound` before purge when an operator needs delivery to stop as well as clearing the backlog.
