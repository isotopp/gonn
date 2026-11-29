# gonn implementation tickets

## Dependency map

Arrows point from a prerequisite to the ticket that depends on it.

```mermaid
flowchart TB
    subgraph transit["Stage 1A · Operator-managed transit"]
        T01["T-01 · Site bootstrap"]
        T02["T-02 · Local control"]
        T03["T-03 · Group catalogue"]
        T04["T-04 · Transit peers"]
        T05["T-05 · Inbound TLS"]
        T06["T-06 · Cyclic spool"]
        T07["T-07 · IHAVE intake"]
        T08["T-08 · Streaming intake"]
        T09["T-09 · Effective subscriptions"]
        T10["T-10 · Outbound queues"]
        T11["T-11 · Outbound delivery"]
        T12["T-12 · Peer controls"]
        T13["T-13 · Storage sync"]
        T14["T-14 · Cycbuff lifecycle"]
        T15["T-15 · Expiry"]
        T16["T-16 · Group control review"]
        T17["T-17 · Cancels"]
        T18["T-18 · Supersedes"]
        T19["T-19 · Restart recovery"]
        T20["T-20 · TLS rotation"]
        T21["T-21 · INN relay checkpoint"]
    end
    subgraph self_service["Stage 1B · Peer self-service"]
        T22["T-22 · HTTPS peer login"]
        T23["T-23 · Subscription REST API"]
        T24["T-24 · Bundled app"]
        T25["T-25 · Transit release gate"]
    end
    subgraph reader["Stage 2 · Authenticated NNRP"]
        T26["T-26 · Reader login"]
        T27["T-27 · Groups and overview"]
        T28["T-28 · Article retrieval"]
        T29["T-29 · Reader release gate"]
    end
    subgraph posting["Stage 3 · NNRP posting"]
        T30["T-30 · POST injection"]
        T31["T-31 · Owned-post withdrawals"]
        T32["T-32 · Posting release gate"]
    end

    T01 --> T02
    T02 --> T03
    T02 --> T04
    T01 --> T05
    T04 --> T05
    T01 --> T06
    T03 --> T07
    T05 --> T07
    T06 --> T07
    T07 --> T08
    T03 --> T09
    T04 --> T09
    T07 --> T10
    T09 --> T10
    T10 --> T11
    T08 --> T12
    T11 --> T12
    T02 --> T13
    T07 --> T13
    T13 --> T14
    T10 --> T15
    T14 --> T15
    T03 --> T16
    T08 --> T16
    T10 --> T16
    T08 --> T17
    T11 --> T17
    T15 --> T17
    T17 --> T18
    T12 --> T19
    T15 --> T19
    T18 --> T19
    T02 --> T20
    T05 --> T20
    T16 --> T21
    T19 --> T21
    T20 --> T21
    T04 --> T22
    T20 --> T22
    T21 --> T22
    T09 --> T23
    T10 --> T23
    T22 --> T23
    T23 --> T24
    T21 --> T25
    T24 --> T25
    T25 --> T26
    T26 --> T27
    T27 --> T28
    T28 --> T29
    T29 --> T30
    T30 --> T31
    T31 --> T32

    classDef gate stroke-width:3px;
    class T21,T25,T29,T32 gate;
```

## Problem statement

Build the approved [gonn stories](user-stories.md) as three independently verifiable releases. First prove encrypted relay with operator-managed subscriptions, then complete transit with peer self-service. Add authenticated reading in the second release and posting in the third.

## Scope and approval

This is the ticket and verification plan for whole-set approval. The approved story baseline is `72c51d5`. Record the integration branch and actual starting commit here when implementation begins. All tickets are planned. Record their status and merge commits as they land.

Use the [epic glossary](GLOSSARY.md) for terminology and the story set for exact defaults, protocol policy, and approved CLI shapes. The [future-work list](future-work.md) remains outside the implementation plan.

## Definition of done

- Complete each code ticket in a small behavior-level slice. Start with a failing check through the identified interface, implement the behavior, and pass the check. Prefer process, socket, NNTP, HTTPS, and browser boundaries. The storage and queue component interfaces are also proposed test seams for cases such as wraparound and advancing time.
- For documentation and manual verification tickets, review the instructions or run the described check without adding an automated suite for that ticket. Reader-client interoperability and performance remain manual. Use Usenapp, Thunderbird, and tin for the reader smoke test.
- Merge prerequisites and verify them before starting dependent work. Use separate worktrees for independent ready tickets, honoring the shared-code conflicts below. Merge one ticket at a time and rerun its verification on the merged result, plus `go test ./...` for Go changes and the Vite build and Vitest for app changes. Review and resolve integration failures before releasing dependent work.
- The relay checkpoint is T-21. The transit, reader, and posting release gates are T-25, T-29, and T-32. The workflow's final epic review follows the last gate.

## Stage 1A · Operator-managed transit

### T-01 · Bootstrap and run a gonn site

**Stories** US-01, US-13. **Prerequisites** none.

**Acceptance criteria.** Replace the starter with `gonn init` and foreground `gonn serve`. Generate a site directory and validated YAML for separate service settings and configurable data paths. Default to a generated self-signed certificate and accept an existing PEM chain and matching key. Make provisioned storage available to the cycbuff implementation in T-06.

**Verification.** Run the built executable against temporary site directories. Start with generated and supplied TLS pairs, reject a mismatched pair, and reject invalid or missing site configuration without starting the daemon.

### T-02 · Administer and reload a running site

**Stories** US-01, US-08, US-13. **Prerequisites** T-01.

**Acceptance criteria.** Serve local control requests through a filesystem-permission-protected Unix socket. Add `gonn stats`, `gonn reload`, and the operator commands for site-wide settings. Route live changes through the daemon. Implement shared same-directory atomic YAML replacement. A failed reload leaves active settings in service, and startup ignores orphan temporary files.

**Verification.** Through the CLI, read status, activate a valid hand edit, and reject an invalid edit while status continues to work. Inspect socket access from an unauthorized OS identity and exercise startup with an orphan YAML file.

### T-03 · Manage the carried-group catalogue

**Stories** US-04, US-09, US-11, US-13, US-17, US-19. **Prerequisites** T-02.

**Acceptance criteria.** Manage group names and moderation state through `gonn operator group`. Provide group matching for subscription and access policy. Start with an empty selection, apply matching patterns by dot-component specificity, allow a more-specific include to restore an excluded group, and give denials equal-specificity precedence. Keep first-match ordering for the separate storage-rule list.

**Verification.** Use the CLI to create and remove a group and verify the results after restart. Check policy outcomes for `comp.*,kiel.*,!comp.test`, `comp.*,!comp.lang.*,comp.lang.ruby`, and `comp.*,!comp.*`. A group named `local.admin` follows the same rules.

### T-04 · Provision authenticated transit peers

**Stories** US-02, US-13, US-16. **Prerequisites** T-02.

**Acceptance criteria.** Manage named peers through `gonn peer`, with independent inbound and outbound agreements. Store primary inbound credential verifiers in peer identity YAML and configure outbound credentials for server-to-server login. Support rotation through the local operator interface. Expose the resolved feed identity to transit and subscription authorization.

**Verification.** Provision inbound-only, outbound-only, and bidirectional peers through CLI and reload. Verify persisted directions, credential rotation, and invalid changes leaving the prior peer configuration active. T-05 exercises the resulting identities on the wire.

### T-05 · Accept authenticated TLS transit sessions

**Stories** US-01, US-02. **Prerequisites** T-01, T-04.

**Acceptance criteria.** Start the transit listener with NNRP disabled. Offer implicit TLS and mandatory STARTTLS. Permit transport negotiation and capability discovery before TLS. Enable `AUTHINFO USER/PASS` only under TLS and require an authenticated feed identity for article operations.

**Verification.** Use an NNTP client to authenticate on both TLS paths, check pre-TLS command restrictions, reject bad credentials, and deny an article operation until authentication succeeds.

### T-06 · Retain immutable bodies in a cyclic spool

**Stories** US-01, US-05, US-10, US-20. **Prerequisites** T-01.

**Acceptance criteria.** Preallocate the default 1 GiB cycbuff at bootstrap and support smaller fixture buffers. Store each retained article's unframed headers and body in one immutable record, with wrap-safe tokens. Persist exact Message-ID, token, full group membership, posting and arrival times, parsed `Expires` when present, and the approved 512-byte header caches in SQLite. Keep history distinct from body availability. A token stale at lookup fails and the accepted in-flight overwrite behavior applies.

**Verification.** Use the storage interface to file and retrieve one MIME crosspost by token, reopen the store, and wrap a tiny buffer. Show that earlier stale tokens fail, a surviving token still returns its bytes, and the full group set survives a cached-prefix boundary. Check default bootstrap allocation through the CLI.

### T-07 · Admit and file inbound IHAVE articles

**Stories** US-02, US-03, US-04, US-05, US-06, US-10. **Prerequisites** T-03, T-05, T-06.

**Acceptance criteria.** Implement inbound `IHAVE` with protocol framing, history checks, and well-defined transfer outcomes. Admit conforming articles only when at least one group is carried. Enforce the default 128 KiB limit and the 90-day default age cutoff using `Injection-Date` or `Date`. Select the first matching storage rule for the full crosspost, with a default cycbuff catch-all. Accept trash into history and omit a body and any future delivery work.

**Verification.** Drive `IHAVE` over authenticated NNTP with a carried/uncarried MIME crosspost, a duplicate, an invalid or oversized article, an article outside the age window, and a trash match. Verify framing removal, storage selection, and the corresponding wire dispositions.

### T-08 · Accept streamed inbound articles

**Stories** US-02, US-03, US-04. **Prerequisites** T-07.

**Acceptance criteria.** Add `CHECK` and `TAKETHIS` and enable streaming capability. Use the same admission and history path as `IHAVE`. Correlate responses by Message-ID and distinguish refusal, temporary deferral, and rejection after body transfer.

**Verification.** Pipeline distinct offers, a duplicate, and a malformed transfer over TLS. Verify correlated responses and that a successful arrival remains a duplicate when offered through the other transfer path.

### T-09 · Publish operator-managed effective subscriptions

**Stories** US-09, US-13, US-17. **Prerequisites** T-03, T-04.

**Acceptance criteria.** Give each peer its admin limits, requested subscription, effective config, and identity YAML. Generate the intersection for live operator edits and explicit reload, retaining requests outside current limits. Supply the active effective policy for routing. Honor the last complete effective file on startup and ignore orphan temp files without cross-file reconciliation.

**Verification.** Through the CLI and reload, set a request wider than the operator limit, widen the limit, and observe newly eligible groups. Start with complete files from different revisions and verify that the last complete effective policy controls routing.

### T-10 · Queue downstream work at article acceptance

**Stories** US-03, US-06, US-08, US-09. **Prerequisites** T-07, T-09.

**Acceptance criteria.** For each retained article, enqueue one Message-ID per matching peer using its effective policy at acceptance. Match against the complete `Newsgroups` set. Skip the source peer, destinations already represented in `Path`, and trash. Keep queues independently resumable and default the time window to 7 days. Drop oldest work on expiry and choose eligible entries newest first. Preserve queued selection across edits.

**Verification.** Through the queue interface, inspect entries for a qualifying crosspost with a matching group past the cached header prefix. Test multi-group deduplication, Path exclusion, trash, restart, narrowed subscriptions, and the recent portion of an over-age backlog.

### T-11 · Deliver queued articles to authenticated downstreams

**Stories** US-02, US-03, US-05, US-09. **Prerequisites** T-10.

**Acceptance criteria.** Establish verified outbound TLS sessions and authenticate per feed agreement. Deliver with streaming and `IHAVE` fallback. Resolve each queued ID on send and skip missing bodies. Preserve original bytes apart from NNTP framing and allowed trace changes, prepend the local `Path`, and handle `Xref` separately from stored article bytes. Preserve `Distribution`, MIME, and lock headers. Handle one peer's retry independently of other deliveries.

**Verification.** With two downstream fixtures, show newest-first delivery, fallback, temporary failure and retry, rejection of an invalid peer TLS identity, and a missing body after wrap. Compare the delivered article and trace against the received record.

### T-12 · Pause, inspect, and purge peer delivery

**Stories** US-09, US-13, US-14. **Prerequisites** T-08, T-11.

**Acceptance criteria.** Implement the approved `gonn peer status`, `pause`, `resume`, and `purge` commands. Default direction to `all`. Stop new inbound or outbound work as requested, let active transfers finish within their deadline, and preserve outbound queues on pause. Purge removes waiting IDs and reports the count.

**Verification.** Use a bidirectional peer to pause one direction during a transfer and observe the other direction progress. Inspect queue size before and after purge, then resume and verify that cleared IDs stay absent while new work succeeds.

### T-13 · Configure and activate cycbuff allocations

**Stories** US-06, US-07, US-13. **Prerequisites** T-02, T-07.

**Acceptance criteria.** Implement `gonn storage buffer add`, the storage-rule commands, and `gonn storage sync`. Apply first-match rules and require a final catch-all. Interpret all approved `K`/`KB`/`KiB`, `M`/`MB`/`MiB`, and `G`/`GB`/`GiB` aliases as binary and display canonical suffixes. Validate and preallocate before activating new rules so a failed sync preserves active storage.

**Verification.** Through CLI and transit, stage a buffer and rule change, confirm routing changes only after sync, and independently check alias equivalence, first-match behavior on a crosspost, and allocation failure.

### T-14 · Inspect, retire, and drain cycbuffs

**Stories** US-07, US-10, US-13. **Prerequisites** T-13.

**Acceptance criteria.** Implement `gonn storage buffer list [<name>]`, `retire`, `drain`, and `remove`. Show capacity, write state, article counts, and per-article posting age deadlines as applicable. Redirect writes before retiring a buffer and preserve retrieval of its existing tokens. Mark drained bodies unavailable immediately and only delete a retired buffer once article references clear.

**Verification.** Replace a live buffer through CLI. Verify reads through original tokens before drain, unavailable bodies afterward, and refusal to remove a referenced buffer. Verify removal separately with an empty retired buffer. T-15 verifies removal of a formerly populated buffer after cleanup.

### T-15 · Run scheduled and on-demand expiry

**Stories** US-07, US-09, US-10, US-13, US-20. **Prerequisites** T-10, T-14.

**Acceptance criteria.** Run `gonn operator expire` and default scheduled maintenance to 03:14 server-local time. Clear stale group references and queue work. Retain history for available bodies and for absent bodies still within the posting-age window. Age out articles in retired buffers at the posting cutoff. Keep active buffer expiry tied to wraparound and explicit withdrawal.

**Verification.** Combine the operator CLI and storage interface to sweep wrapped and retired buffers. Verify that a recent expired ID remains known and an older offer fails on age after its history entry is pruned. Remove a retired buffer once the sweep clears its final reference. Verify the next scheduled run against a controlled server-local clock.

### T-16 · Review received group control messages

**Stories** US-04, US-11, US-13. **Prerequisites** T-03, T-08, T-10.

**Acceptance criteria.** Retain pending `newgroup` and `rmgroup` requests that enter through carried groups and would change the local catalogue. Implement `gonn operator controlmsg list`, `ignore`, and `approve`. Make approval local and keep normal relay policy for the control article. Group removal stops new filing while retained bodies follow their ordinary lifetime.

**Verification.** Offer a new-group proposal via a carried admin group and verify no catalogue change before approval. Approve, ignore, and reoffer proposals and confirm the final catalogue and unaffected downstream relay.

### T-17 · Apply cancels and retain pending withdrawals

**Stories** US-10, US-12. **Prerequisites** T-08, T-11, T-15.

**Acceptance criteria.** Implement ordinary admission and the configured initial withdrawal policy, followed by exact group-set checks for unlocked targets or a single matching Cancel-Key for locked targets. Expire the whole article in metadata. Wait for unknown targets for the configurable window, defaulting to one hour, acknowledge successful receipt of a pending request, and discard it at the deadline. Apply arrival age checks before considering an arriving target.

**Verification.** Use NNTP and downstream fixtures to test an unlocked match and mismatch, policy denial, a multi-lock target, a cancellation received first, and expiry of an unmatched request. Verify unavailable bodies cannot be sent after a cancel.

### T-18 · Accept supersedes only after withdrawal resolves

**Stories** US-03, US-12. **Prerequisites** T-17.

**Acceptance criteria.** Apply the same withdrawal rules to `Supersedes`. Validate the replacement before any withdrawal. Accept as ordinary work after a successful withdrawal or evidence of a previously expired target. For an unknown target, return normal transfer success and hold the replacement outside reader and relay availability. Release qualifying replacements on resolution and discard unmatched ones at the deadline.

**Verification.** Exercise both wire paths and check `239 <message-id>` and `235` for pending replacements. Cover a known expired target, a valid key, an invalid key, a forgotten target, a target arriving before the deadline, and final discard without delivery.

### T-19 · Resume useful work after abrupt interruption

**Stories** US-01, US-05, US-08, US-09, US-12. **Prerequisites** T-12, T-15, T-18.

**Acceptance criteria.** Recover the resumable spool and per-peer queues by inspecting active write regions and queue tails. Preserve surviving work and quickly resume fresh acceptance without scanning the full retained spool. Allow the roughly one-second best-effort loss target and history that still remembers a lost body. Pending requests obey their original deadline after restart.

**Verification.** Stop the server abruptly during active ingest with one peer offline. Restart with a partial tail and verify new ingest, surviving queues, and absent-body handling. Confirm bounded recovery work with retained older buffers in the fixture. The operator's load smoke test covers the recovery target at deployment scale.

### T-20 · Rotate TLS material during operation

**Stories** US-01, US-02, US-13, US-15. **Prerequisites** T-02, T-05.

**Acceptance criteria.** Reload a configured certificate and private key pair on `gonn reload` and check them at least daily. Activate a valid pair for new connections and keep serving with the last valid pair if replacement material is invalid. Document initial copying from Apache `mod_md` and a renewal hook using its installed event.

**Verification.** Observe fingerprints on new TLS connections after explicit and scheduled reload. Exercise a mismatched key while the old pair is in service. Review the Apache example against the documented installed-event workflow.

### T-21 · Prove operator-managed relay against stock INN

**Stories** US-01–US-15. **Prerequisites** T-16, T-19, T-20.

**Acceptance criteria.** Record a reproducible stock INN fixture with a TLS tunnel on the INN side. Configure INN to accept a feed from peer `gonn`, using `gonn` as the outbound login from gonn to INN. Configure the reverse feed separately. Demonstrate core transit with NNRP disabled and operator-managed subscriptions.

**Verification.** Record the INN version, endpoints, and transfer observations. Exchange articles in both directions, observe authentication and wire dispositions, and verify one crosspost through storage and forwarding. Exercise an offline downstream and confirm a healthy downstream progresses. Review the explicit `Distribution` and `Supersedes` policies against the observed transfers.

## Stage 1B · Peer self-service

### T-22 · Authorize peer subscription management over HTTPS

**Stories** US-13, US-16. **Prerequisites** T-04, T-20, T-21.

**Acceptance criteria.** Use HTTP Basic on the HTTPS management service. Grant the primary transit login and dedicated peer-management accounts access to their own peer. Implement `gonn peer user add <peer> <username>` and related account operations. Dedicated identities confer only subscription-management access. Use the site's certificate reload behavior.

**Verification.** Provision and revoke a dedicated identity through the CLI. Verify that both valid credential kinds can access their own protected peer resource, that cross-peer and plaintext requests fail, and that dedicated credentials fail transit authentication.

### T-23 · Save peer subscriptions with conditional REST updates

**Stories** US-09, US-16, US-17. **Prerequisites** T-09, T-10, T-22.

**Acceptance criteria.** Expose a documented read and update resource for the authenticated peer's requested, allowed, and effective subscription. Publish a strong ETag for the current representation and require its value in `If-Match` for updates. Reject missing and stale preconditions with appropriate HTTP replies. Use daemon serialization and atomic file replacement for peer writes, retaining the existing per-file recovery rule and fixed enqueue-time policy.

**Verification.** Use direct HTTPS calls with two clients to read the same version, save once, and reject the stale save without replacing the current file. Exercise an admin limit change during editing and confirm the delivery effect on newly received articles. Existing queued work follows its prior selection.

### T-24 · Bundle the subscription app in the executable

**Stories** US-01, US-16, US-18. **Prerequisites** T-23.

**Acceptance criteria.** Build a TypeScript app with Vite and embed the production assets in the gonn executable. Provide peer login, subscription viewing and editing, and a way to reload after a stale-save conflict. Use the same REST resource as direct clients.

**Verification.** Cover save and conflict behavior with Vitest. Build the app and the executable, then serve the app from a directory containing only the binary and runtime site files. Save in the browser and observe the change using the direct API.

### T-25 · Verify the complete transit release

**Stories** US-01, US-02, US-08, US-09, US-16–US-18. **Prerequisites** T-21, T-24.

**Acceptance criteria.** Verify authenticated relay and peer subscription management together from a clean single-binary install. Document the manual load and restart smoke procedure and record the operator's result when the procedure runs on a Linux host with local SSD storage.

**Verification.** Repeat the INN fixture after a peer edit through REST and through the app. Verify that a requested group outside the admin limits stays out of the effective subscription and that queued selection stays fixed. In the manual load smoke test, check sustained ingest and fan-out with an offline downstream, then abrupt restart and newest-first catch-up. Record throughput, observed restart time, available backlog, and any loss observed. The load run stays outside the automated suite.

## Stage 2 · Authenticated NNRP

### T-26 · Enable the separate authenticated reader service

**Stories** US-01, US-13, US-19. **Prerequisites** T-25.

**Acceptance criteria.** Expose a separately enabled TLS NNRP service and manage dedicated accounts and group access through `gonn user`. Honor global and per-account disable settings. Separate transit and subscription identities from NNRP authentication. Keep the transit service usable while NNRP is disabled.

**Verification.** Check daemon startup and listener configuration, and exercise reader login over the protocol with an enabled and a disabled reader and with transit and subscription credentials. Verify the transit listener still accepts transfers when NNRP is off. Manual client interoperability follows at T-29.

### T-27 · Browse retained groups and overview

**Stories** US-05, US-10, US-19, US-20. **Prerequisites** T-26.

**Acceptance criteria.** Make retained articles from the transit stage browsable by indexing complete group memberships. Assign increasing per-group numbers in arrival order and preserve them across restart, expiry, and new ingest. Return permitted group discovery, counts and watermarks, article numbers, and overview in article-number order. Permit stale overview until maintenance. Use complete header values where required even when the cache holds a prefix.

**Verification.** Use the NNRP command interface to browse articles received before activation, compare a crosspost's article numbers, and verify ordered ranges through startup, overwrite, and cleanup. Check that hidden groups cannot be selected or discovered.

### T-28 · Retrieve retained articles under reader access rules

**Stories** US-12, US-19, US-21. **Prerequisites** T-27.

**Acceptance criteria.** Authorize numeric, current-article, and direct Message-ID retrieval consistently with overview and group access. Allow direct lookup of a crosspost when any filed group is allowed and preserve its full `Newsgroups` header. Emit local `Xref` where applicable. Return withdrawn or overwritten articles as unavailable.

**Verification.** Exercise reader commands with a visible crosspost, an article filed only in inaccessible groups, a withdrawn item, and a stale token. Check that lookup by Message-ID cannot bypass group access and returns the same body as permitted numeric lookup.

### T-29 · Verify reader interoperability manually

**Stories** US-19–US-21. **Prerequisites** T-28.

**Acceptance criteria.** Record login, discovery, overview, and retrieval results for Usenapp, Thunderbird, and tin on the integrated reader release.

**Verification.** The operator uses the three clients to browse an allowed group, retrieve a crosspost and an article retained before NNRP was enabled, and observe unavailable bodies after expiry. Use an NNRP command transcript alongside the clients for access checks or direct Message-ID features a client does not expose. Record client versions and observations.

## Stage 3 · NNRP posting

### T-30 · Inject authenticated reader posts

**Stories** US-04, US-05, US-09, US-19, US-20, US-22. **Prerequisites** T-29.

**Acceptance criteria.** Accept `POST` on the enabled authenticated reader service and validate every destination under the account's group rules. Default `crosspost-limit` to five and reject crossposts containing moderated destinations. Complete required injection headers and use the same history, storage, group index, and downstream queue as transit. Preserve accepted MIME and file each crosspost as one body.

**Verification.** Submit MIME posts and rejected group combinations through `POST`. Verify one Message-ID and body, two local article numbers, one delivery to each eligible downstream, and no publication for denied, moderated, or over-limit submissions.

### T-31 · Let authenticated posters withdraw their articles

**Stories** US-12, US-22, US-23. **Prerequisites** T-30.

**Acceptance criteria.** Add a gonn Cancel-Lock on injection and preserve any client-supplied locks. Associate the article with its authenticated owner and retain the data needed to generate its Cancel-Key for a configurable 30 days by default, separately from history and body retention. On a qualifying owner request, supply the matching key and apply local withdrawal policy. Give a replacement its own new Cancel-Lock.

**Verification.** Use `POST` to publish an article with a client lock, cancel or supersede as its owner, and refuse an equivalent request from a different account. Show that an eligible owner can still withdraw after body expiry while the metadata is retained and that a replacement can itself be withdrawn.

### T-32 · Verify the complete posting release

**Stories** US-19–US-23. **Prerequisites** T-31.

**Acceptance criteria.** Record a complete post, read, forward, and withdraw journey through the integrated server, with evidence that posting leaves the existing reader and transit behavior working.

**Verification.** Run the manual posting smoke test using an existing newsreader and the INN feed fixture. Check authenticated input, stable per-group numbering, downstream receipt, and cancel or supersede behavior. Include the negative access and crosspost-limit cases. Recheck the reader and transit gates on the release candidate.

## Shared-code conflicts

These are edit conflicts, separate from behavior dependencies. Coordinate at dispatch time and serialize tickets where the actual files overlap.

| Shared area | Tickets likely to edit it | Coordination |
|---|---|---|
| Command entry, startup, configuration and reload | T-01–T-06, T-09, T-12–T-16, T-20, T-22–T-24, T-26 | Merge the initial entry point and control socket first. Keep command handlers in their owning modules. Serialize additions to shared dispatch, configuration or bootstrap files if they overlap. |
| Transit admission, NNTP session state and accepted-article hooks | T-05, T-07, T-08, T-10–T-12, T-16–T-19, T-30–T-31 | Agree on the shared admission and routing contracts through T-07 and T-10. Serialize changes that touch the same state transitions or article acceptance path. |
| SQLite schema, cycbuff state and expiry | T-06, T-07, T-10, T-13–T-19, T-27, T-28, T-30, T-31 | Coordinate migrations in a single ordered sequence. Serialize changes to token validity, lifetime state and schema while allowing independent protocol or CLI work in separate files. |
| Peer config and effective-policy publication | T-04, T-09, T-12, T-22, T-23 | Use the daemon's shared writer and effective snapshot. Changes to identity YAML or subscription activation serialize if they edit the same transaction boundary. |
| Certificate publication and listener wiring | T-05, T-11, T-20, T-22, T-26 | Share certificate reload for inbound services and keep outbound certificate verification with the peer dialer. Serialize shared listener wiring edits. |

## Notes

- The proposed plan permits separate feature work once its prerequisites are merged. The release checkpoints deliberately preserve the sequence of transit, reader, and posting service delivery.
- The operator-provided INN 2.8.0 (20261127 prerelease) NNRP endpoint is `192.168.1.10:1119`, using STARTTLS and a self-signed certificate for `server.local`. It is available for Stage 2 comparisons and injection smoke tests. The `gonn` account uses `RPIN` access limited to `local.*`. Supply test passwords separately.
- The `gonn` account authenticated over STARTTLS and submitted a synthetic, previously uninjected `local.test` article with `IHAVE`. INN returned `335` for the offer, `235` after transfer, and `220` on readback. This endpoint advertises `IHAVE` for NNRP injection. T-21 still needs the INN transit fixture to prove relay of already-injected articles and streaming. Pin its INN version and use the INN-side TLS tunnel approved in the stories. [INN reader access flags](https://www.eyrie.org/~eagle/software/inn/docs/readers.conf.html#ACCESS-GROUP-PARAMETERS)
- The automated NNRP checks proposed here use direct protocol exchanges for server behavior. Client interoperability and performance remain operator smoke tests.
