# gonn implementation tickets

## Dependency map

Arrows point from a prerequisite to the ticket that depends on it.
Letter suffixes identify follow-up slices and preserve existing ticket IDs.

```mermaid
flowchart TB
    subgraph transit["Stage 1A · Operator-managed transit"]
        T01["T-01 · Site bootstrap"]
        T02["T-02 · Local control"]
        T03["T-03 · Group catalogue"]
        T04["T-04 · Transit peers"]
        T05["T-05 · Inbound TLS"]
        T06["T-06 · Cyclic spool"]
        T06B["T-06B · Article metadata"]
        T07["T-07 · IHAVE intake"]
        T08["T-08 · Streaming intake"]
        T09["T-09 · Effective subscriptions"]
        T10["T-10 · Outbound queues"]
        T11["T-11 · Outbound IHAVE"]
        T11B["T-11B · Outbound streaming"]
        T11C["T-11C · Delivery retries and isolation"]
        T12["T-12 · Peer controls"]
        T13["T-13 · Storage sync"]
        T14["T-14 · Cycbuff lifecycle"]
        T15["T-15 · Expiry"]
        T16["T-16 · Group control review"]
        T17B["T-17B · INN auth withdrawals"]
        T18B["T-18B · Ordinary supersede admission"]
        T19["T-19 · Restart recovery"]
        T20["T-20 · TLS rotation"]
        T21["T-21 · INN relay checkpoint"]
        T21B["T-21B · INN auth interop"]
    end
    subgraph self_service["Stage 1B · Peer self-service"]
        T22["T-22 · HTTPS peer login"]
        T23["T-23 · Subscription REST API"]
        T24["T-24 · Bundled app"]
        T25["T-25 · Transit release gate"]
    end
    subgraph reader["Stage 2 · Authenticated NNRP"]
        T26["T-26 · Reader login"]
        T27["T-27 · Stable group numbering"]
        T27B["T-27B · Groups and overview"]
        T28["T-28 · Article retrieval"]
        T29["T-29 · Reader release gate"]
    end
    subgraph posting["Stage 3 · NNRP posting"]
        T30["T-30 · POST injection"]
        T31["T-31 · Local post ownership"]
        T31B["T-31B · Owner cancellation"]
        T31C["T-31C · Owner supersede"]
        T32["T-32 · Posting release gate"]
    end

    T01 --> T02
    T02 --> T03
    T02 --> T04
    T01 --> T05
    T04 --> T05
    T01 --> T06
    T06 --> T06B
    T03 --> T07
    T05 --> T07
    T06B --> T07
    T07 --> T08
    T03 --> T09
    T04 --> T09
    T07 --> T10
    T09 --> T10
    T10 --> T11
    T11 --> T11B
    T11B --> T11C
    T08 --> T12
    T11C --> T12
    T02 --> T13
    T07 --> T13
    T13 --> T14
    T10 --> T15
    T14 --> T15
    T03 --> T16
    T08 --> T16
    T10 --> T16
    T08 --> T17B
    T11C --> T17B
    T15 --> T17B
    T17B --> T18B
    T12 --> T19
    T15 --> T19
    T02 --> T20
    T05 --> T20
    T16 --> T21
    T19 --> T21
    T20 --> T21
    T21 --> T21B
    T18B --> T21B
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
    T27 --> T27B
    T27B --> T28
    T28 --> T29
    T29 --> T30
    T30 --> T31
    T31 --> T31B
    T17B --> T31B
    T31B --> T31C
    T18B --> T31C
    T30 --> T32

    classDef gate stroke-width:3px;
    class T21,T21B,T25,T29,T32 gate;
```

## Problem statement

Build the approved [gonn stories](user-stories.md) as three independently verifiable releases. First prove encrypted relay with operator-managed subscriptions, then complete transit with peer self-service. Add authenticated reading in the second release and posting in the third.

## Scope and approval

The approved story baseline is `72c51d5`. The integration branch is `codex/gonn-integration`, starting at `c5818c3fb210bda5de4c52fc84a14a1f05b6e59d`. Tickets are planned unless recorded as merged, verified, or deferred below.

Story revision `1f2edcc` specifies INN `auth` behavior for local withdrawal under US-12. T-17B supersedes T-17 and T-18B supersedes T-18. T-21B verifies the replacement behavior.

The approved direct Go dependencies are `go.yaml.in/yaml/v3`, `github.com/spf13/cobra`, `modernc.org/sqlite`, `golang.org/x/crypto/argon2`, `golang.org/x/term`, and `golang.org/x/sys/unix`. Use handwritten SQL through `database/sql`. Pin and vendor Go dependencies. T-24 uses TypeScript, Vite, and Vitest with an npm lockfile and embeds the production build in the Go executable.

Use the [epic glossary](GLOSSARY.md) for terminology and the story set for exact defaults, protocol policy, and approved CLI shapes. The [future-work list](../../future-work.md) remains outside the implementation plan.

## Definition of done

- Complete each code ticket in a small behavior-level slice. Start with a failing check through the identified interface, implement the behavior, and pass the check. Prefer process, socket, NNTP, HTTPS, and browser boundaries. The storage and queue component interfaces are also proposed test seams for cases such as wraparound and advancing time.
- For documentation and manual verification tickets, review the instructions or run the described check without adding an automated suite for that ticket. Reader-client interoperability and performance remain manual. Use tin and a direct NNRP transcript for this reader release. Clean Express and Thunderbird checks are deferred.
- Merge prerequisites and verify them before starting dependent work. Use separate worktrees for independent ready tickets, honoring the shared-code conflicts below. Merge one ticket at a time and rerun its verification on the merged result, plus `go test ./...` for Go changes and the Vite build and Vitest for app changes. Review and resolve integration failures before releasing dependent work.
- The relay checkpoint is T-21. The transit, reader, and posting release gates are T-25, T-29, and T-32. The workflow's final epic review follows the last gate.

## Stage 1A · Operator-managed transit

### T-01 · Bootstrap and run a gonn site

**Status** Merged as `00d9bd9`. The executable tests and offline vendored Linux build passed on the integration branch.

**Stories** US-01, US-13. **Prerequisites** none.

**Acceptance criteria.** Initialize the Go module and implement `gonn init` and foreground `gonn serve`. Generate a site directory and validated YAML for separate service settings and configurable data paths. Default to a generated self-signed certificate and accept an existing PEM chain and matching key. Provide a storage initialization point for T-06.

**Verification.** Run the built executable against temporary site directories. Start with generated and supplied TLS pairs, reject a mismatched pair, and reject invalid or missing site configuration without starting the daemon.

### T-02 · Administer and reload a running site

**Status** Merged as `3d53614`. The integrated tests passed. On Linux, UID `nobody` received permission denied when dialing the owner-only socket, and a failed reload preserved the active settings.

**Stories** US-01, US-08, US-13. **Prerequisites** T-01.

**Acceptance criteria.** Serve local control requests through a filesystem-permission-protected Unix socket. Add `gonn stats`, `gonn reload`, and the operator commands for site-wide settings. Route live changes through the daemon. Implement shared same-directory atomic YAML replacement. A failed reload leaves active settings in service, and startup ignores orphan temporary files.

**Verification.** Through the CLI, read status, activate a valid hand edit, and reject an invalid edit while status continues to work. Inspect socket access from an unauthorized OS identity and exercise startup with an orphan YAML file.

### T-03 · Manage the carried-group catalogue

**Status** Merged as `f973d70`. The integrated tests passed for CLI persistence, policy specificity, and ordered storage rules.

**Stories** US-04, US-09, US-11, US-13, US-17, US-19. **Prerequisites** T-02.

**Acceptance criteria.** Manage group names and moderation state through `gonn operator group`. Provide group matching for subscription and access policy. Start with an empty selection, apply matching patterns by dot-component specificity, allow a more-specific include to restore an excluded group, and give denials equal-specificity precedence. Keep first-match ordering for the separate storage-rule list.

**Verification.** Use the CLI to create and remove a group and verify the results after restart. Check policy outcomes for `comp.*,kiel.*,!comp.test`, `comp.*,!comp.lang.*,comp.lang.ruby`, and `comp.*,!comp.*`. A group named `local.admin` follows the same rules.

### T-04 · Provision authenticated transit peers

**Status** Merged as `583f238`. The combined vendored suite passed for independent feed agreements, credential rotation, and rollback of invalid changes.

**Stories** US-02, US-13, US-16. **Prerequisites** T-02.

**Acceptance criteria.** Manage named peers through `gonn peer`, with independent inbound and outbound agreements. Store primary inbound credential verifiers in peer identity YAML and configure outbound credentials for server-to-server login. Support rotation through the local operator interface. Expose the resolved feed identity to transit and subscription authorization.

**Verification.** Provision inbound-only, outbound-only, and bidirectional peers through CLI and reload. Verify persisted directions, credential rotation, and invalid changes leaving the prior peer configuration active. T-05 exercises the resulting identities on the wire.

### T-05 · Accept authenticated TLS transit sessions

**Status** Merged as `36b47b2`. The integrated wire tests passed for implicit TLS, mandatory STARTTLS, authentication, and transactional listener changes.

**Stories** US-01, US-02. **Prerequisites** T-01, T-04.

**Acceptance criteria.** Start the transit listener with NNRP disabled. Offer implicit TLS and mandatory STARTTLS. Permit transport negotiation and capability discovery before TLS. Enable `AUTHINFO USER/PASS` only under TLS and require an authenticated feed identity for article operations.

**Verification.** Use an NNTP client to authenticate on both TLS paths, check pre-TLS command restrictions, reject bad credentials, and deny an article operation until authentication succeeds.

### T-06 · Retain immutable bodies in a cyclic spool

**Status** Merged as `fd5d838`. The integrated tests passed, including Linux spool tests and filesystem confirmation that the default cycbuff allocated all 1,073,741,824 bytes.

**Stories** US-01, US-05, US-08. **Prerequisites** T-01.

**Acceptance criteria.** Preallocate the default 1 GiB cycbuff at bootstrap and support smaller fixture buffers. Store each retained article's unframed headers and body in one immutable record with a wrap-safe token. A token stale at lookup fails and the accepted in-flight overwrite behavior applies. Recover complete surviving records from the active write region after a partial write.

**Verification.** Write one MIME crosspost through the spool interface and compare its bytes after reopen. Wrap a tiny buffer and verify that a stale token cannot return the replacement record and that a surviving token still returns its original bytes. Seed an incomplete tail record, reopen, and check that complete records remain readable and new writes succeed. Check default bootstrap allocation through the CLI.

### T-06B · File article metadata and history in SQLite

**Status** Merged as `2a59385`. The integrated suite passed offline. The CGO-free SQLite tests also passed on Linux arm64.

**Stories** US-05, US-10, US-20. **Prerequisites** T-06.

**Acceptance criteria.** File retained articles with their exact Message-ID, spool token, full group memberships, posting and arrival times, parsed `Expires` when present, and the approved 512-byte header caches. Keep history distinct from body availability and support history entries without a body for trash.

**Verification.** File a crosspost through the storage interface and reopen the store. Verify its exact ID, token, timestamps, parsed `Expires`, and full group set across the `Newsgroups` cache boundary. Verify the header cache limits. Overwrite its body and show that the ID remains known while retrieval fails. Verify that a history-only entry has no body.

### T-07 · Admit and file inbound IHAVE articles

**Status** Merged as `e79a176`. Integrated TLS tests passed for transfer dispositions, retry after filing failure, exact retained crosspost bytes, and trash handling.

**Stories** US-02, US-03, US-04, US-05, US-06, US-10. **Prerequisites** T-03, T-05, T-06B.

**Acceptance criteria.** Implement inbound `IHAVE` with protocol framing, history checks, and well-defined transfer outcomes. Admit conforming articles only when at least one group is carried. Enforce the default 128 KiB limit and the 90-day default age cutoff using `Injection-Date` or `Date`. Select the first matching storage rule for the full crosspost, with a default cycbuff catch-all. Accept trash into history and omit a body and any future delivery work.

**Verification.** Start with a carried/uncarried MIME crosspost over authenticated NNTP. Check `335` before the body and `235` after it, then verify framing removal and storage selection. Check that a duplicate gets `435` at offer time. Induce a retryable failure and check `436` followed by successful acceptance on retry. Send separate malformed, oversized, too-old, and zero-carried-group articles. Each gets `437` after transfer and leaves no retained body or accepted history entry. A trash match gets `235`, leaves only history, and gets `435` when reoffered. [RFC 3977 §6.3.2](https://www.rfc-editor.org/rfc/rfc3977.html#section-6.3.2)

### T-08 · Accept streamed inbound articles

**Status** Merged as `c516812`. Integrated wire tests passed for pipelined offers, exact Message-ID replies, retry, and draining rejected transfers.

**Stories** US-02, US-03, US-04. **Prerequisites** T-07.

**Acceptance criteria.** Add `CHECK` and `TAKETHIS` and enable streaming capability. Use the same admission and history path as `IHAVE`. Correlate responses by Message-ID and distinguish refusal, temporary deferral, and rejection after body transfer.

**Verification.** Pipeline `CHECK` for a wanted, temporarily deferred, and already-known ID. Verify `238`, `431`, and `438` respectively, each with the offered ID. Verify the deferred article can be accepted on retry. Pipeline valid and malformed `TAKETHIS` transfers and verify `239` only for the filed article and `439` for the rejected transfer, each with the correct ID. Check that the rejected ID has no retained body or accepted history entry and that an accepted arrival is a duplicate through `IHAVE`. [RFC 4644 §§2.4–2.5](https://www.rfc-editor.org/rfc/rfc4644.html#section-2.4)

### T-09 · Publish operator-managed effective subscriptions

**Status** Merged as `0f3e01b`. The integrated suite passed for same-group intersection, preserving requested patterns after widening limits, and restarting from the last complete effective policy.

**Stories** US-09, US-13, US-17. **Prerequisites** T-03, T-04.

**Acceptance criteria.** Give each peer its admin limits, requested subscription, effective config, and identity YAML. Generate the intersection for live operator edits and explicit reload, retaining requests outside current limits. Supply the active effective policy for routing. Honor the last complete effective file on startup and ignore orphan temp files without cross-file reconciliation.

**Verification.** Through the CLI and reload, set a request wider than the operator limit, then widen the limit. Read the daemon's active effective policy through the policy interface and verify that the preserved request makes the newly permitted groups effective. Start with complete files from different revisions and an orphan temporary file. Verify that the active snapshot comes from the complete effective file. T-10 checks routing against this snapshot.

### T-10 · Queue downstream work at article acceptance

**Status** Merged as `b20128f`. The integrated suite passed for acceptance-time fan-out, source and Path exclusions, newest-first expiry, and independent recovery after a truncated queue WAL.

**Stories** US-03, US-06, US-08, US-09. **Prerequisites** T-07, T-09.

**Acceptance criteria.** For each retained article, enqueue one Message-ID per matching peer using its effective policy at acceptance. Match against the complete `Newsgroups` set. Skip the source peer, destinations already represented in `Path`, and trash. Keep queues independently resumable, recovering complete entries from the queue tail after partial writes. Default the time window to 7 days. Drop oldest work on expiry and choose eligible entries newest first. Preserve queued selection across edits.

**Verification.** Admit a crosspost with a matching group past the cached header prefix and inspect its entries through the queue interface. Check multi-group deduplication, source and Path exclusion, trash, and newest-first order within the configured time window. Change the effective subscription and admit new articles. Verify that only new arrivals use the new selection and previously queued IDs remain queued. Seed an incomplete entry in one queue, reopen, and verify surviving entries, new appends, and the other peer's independent queue state.

### T-11 · Deliver queued articles over authenticated IHAVE

**Status** Merged as `bfb304f`. Integrated wire tests passed for verified implicit TLS and STARTTLS, retry and settlement, Path and Xref handling, and skipping overwritten bodies.

**Stories** US-02, US-03, US-05, US-09. **Prerequisites** T-10.

**Acceptance criteria.** Establish verified outbound TLS sessions, authenticate per feed agreement, and deliver retained work over `IHAVE`. Resolve each queued ID on send and skip missing bodies. Preserve original bytes apart from NNTP framing and allowed trace changes, prepend the local `Path`, and handle `Xref` separately from stored article bytes. Preserve `Distribution`, MIME, and lock headers.

**Verification.** Deliver one queued MIME crosspost to an authenticated downstream fixture. Compare the delivered bytes and trace with the received record. Reject an invalid peer TLS identity before sending credentials. Start with a queued ID whose body has wrapped out and verify that the sender skips it.

### T-11B · Stream outbound transfers with IHAVE fallback

**Status** Merged as `480042b`. Integrated tests passed for streaming negotiation, IHAVE fallback, and exact correlation of out-of-order responses.

**Stories** US-02, US-03. **Prerequisites** T-11.

**Acceptance criteria.** Negotiate outbound streaming and deliver using `CHECK` and `TAKETHIS`. Correlate responses by Message-ID. Use the existing `IHAVE` path when streaming is unavailable.

**Verification.** Use one streaming fixture and one IHAVE-only fixture. Verify that a wanted offer sends a body, a refused offer sends none, and transfer responses associate with their own IDs. Verify fallback and byte preservation.

### T-11C · Settle and retry work independently per downstream

**Status** Merged as `e56f718`. Integrated tests passed for durable deferral, independent peers, and newest-first retry after expiry on both transfer paths.

**Stories** US-03, US-09. **Prerequisites** T-11B.

**Acceptance criteria.** Settle accepted and permanently refused entries for their destination. Keep temporary failures eligible for retry within the queue window on both outbound transfer paths. Send eligible work newest first and allow other downstreams to progress while one is deferred or offline.

**Verification.** Use two downstream fixtures. Defer one destination while the other receives and settles its work. Check queue state after success, permanent refusal, and temporary deferral on both transfer paths. Advance a controlled clock across the queue window, restore the deferred destination, and verify newest-first delivery of the surviving work.

### T-12 · Pause, inspect, and purge peer delivery

**Status** Merged as `8e02e2c`. Integrated bidirectional tests passed for pause, resume, and purge with an active transfer, including both outbound protocols.

**Stories** US-09, US-13, US-14. **Prerequisites** T-08, T-11C.

**Acceptance criteria.** Implement the approved `gonn peer status`, `pause`, `resume`, and `purge` commands. Default direction to `all`. Stop new inbound or outbound work as requested, let active transfers finish within their deadline, and preserve outbound queues on pause. Purge removes waiting IDs and reports the count.

**Verification.** Use a bidirectional peer to pause one direction during a transfer and observe the other direction progress. Inspect queue size before and after purge, then resume and verify that cleared IDs stay absent while new work succeeds.

### T-13 · Configure and activate cycbuff allocations

**Status** Merged as `4584812`. The integrated suite passed for draft persistence, binary unit aliases, ordered routing, physical allocation, and rollback after allocation failure.

**Stories** US-06, US-07, US-13. **Prerequisites** T-02, T-07.

**Acceptance criteria.** Implement `gonn storage buffer add`, the storage-rule commands, and `gonn storage sync`. Apply first-match rules and require a final catch-all. Interpret all approved `K`/`KB`/`KiB`, `M`/`MB`/`MiB`, and `G`/`GB`/`GiB` aliases as binary and display canonical suffixes. Validate and preallocate before activating new rules so a failed sync preserves active storage.

**Verification.** Through CLI and transit, stage a buffer and rule change, confirm routing changes only after sync, and independently check alias equivalence, first-match behavior on a crosspost, and allocation failure.

### T-14 · Inspect, retire, and drain cycbuffs

**Status** Merged as `dc20ca0`. The integrated suite passed for legacy metadata migration, retired body reads, immediate drain, and guarded removal.

**Stories** US-07, US-10, US-13. **Prerequisites** T-13.

**Acceptance criteria.** Implement `gonn storage buffer list [<name>]`, `retire`, `drain`, and `remove`. Show capacity, write state, article counts, and per-article posting age deadlines as applicable. Redirect writes before retiring a buffer and preserve retrieval of its existing tokens. Mark drained bodies unavailable immediately and only delete a retired buffer once article references clear.

**Verification.** Replace a live buffer through CLI. Verify reads through original tokens before drain, unavailable bodies afterward, and refusal to remove a referenced buffer. Verify removal separately with an empty retired buffer. T-15 verifies removal of a formerly populated buffer after cleanup.

### T-15 · Run scheduled and on-demand expiry

**Status** Merged as `786830b`. The integrated suite passed for scheduled and manual expiry, posting cutoffs, retired buffer cleanup, and per-peer queue windows.

**Stories** US-07, US-09, US-10, US-13, US-20. **Prerequisites** T-10, T-14.

**Acceptance criteria.** Run `gonn operator expire` and default scheduled maintenance to 03:14 server-local time. Clear stale group references and queue work. Retain history for available bodies and for absent bodies still within the posting-age window. Age out articles in retired buffers at the posting cutoff. Keep active buffer expiry tied to wraparound and explicit withdrawal.

**Verification.** Combine the operator CLI and storage interface to sweep wrapped and retired buffers. Verify that a recent expired ID remains known and an older offer fails on age after its history entry is pruned. Remove a retired buffer once the sweep clears its final reference. Verify the next scheduled run against a controlled server-local clock.

### T-16 · Review received group control messages

**Status** Merged as `a2d18e2`. Integrated tests passed for persistent proposal review, local approval and removal, and preservation of the control article and its queued delivery.

**Stories** US-04, US-11, US-13. **Prerequisites** T-03, T-08, T-10.

**Acceptance criteria.** Retain pending `newgroup` and `rmgroup` requests that enter through carried groups and would change the local catalogue. Implement `gonn operator controlmsg list`, `ignore`, and `approve`. Make approval local and keep normal relay policy for the control article. Group removal stops new filing while retained bodies follow their ordinary lifetime.

**Verification.** Offer a new-group proposal via a carried admin group and verify no catalogue change before approval. Approve, ignore, and reoffer proposals and confirm the final catalogue and unaffected downstream relay.

### T-17B · Apply INN auth withdrawal rules to cancels

**Status** Merged as `891c41c`. Integrated tests passed for local authorization, early cancels across restart, ordinary relay, and withdrawal during downstream transfer.

**Stories** US-10, US-12. **Prerequisites** T-08, T-11C, T-15.

**Acceptance criteria.** Admit and relay `Control: cancel` articles under ordinary transit rules. Evaluate the requested withdrawal locally. Withdraw a target with retrievable headers when it has no `Cancel-Lock` or when any supplied `Cancel-Key` matches any target lock. A missing or nonmatching key leaves a locked target available. If the headers are unavailable, discard the local request without queuing it or adding a target history entry. Process later target arrivals under ordinary admission. Apply successful withdrawal to the entire local target for retrieval and outgoing delivery. Share the local withdrawal decision with T-18B.

**Removal.** Remove the old cancel behavior, including the withdrawal group filter, exact group-set checks, pending cancel creation and replay, and the code and tests specific to those rules. Discard stored pending cancels without applying them. T-18B removes the remaining shared pending storage and processing.

**Verification.** Exercise an unlocked target with a different group set, a matching key against multiple locks, a missing key, and a nonmatching key. Cancel an unseen target and a target with history but unavailable headers. Restart after the early cancel and verify that the later target can be admitted and delivered normally. Verify ordinary relay of the cancel article and local unavailability of a successfully withdrawn target.

### T-18B · File superseding articles through ordinary admission

**Status** Merged as `891c41c`. Integrated tests passed for both transit commands, replacement visibility and delivery, local withdrawal, and removal of obsolete persisted state on upgrade.

**Stories** US-03, US-12. **Prerequisites** T-17B.

**Acceptance criteria.** File a superseding article that passes ordinary admission under its own Message-ID. Make it available through ordinary retrieval and outgoing delivery regardless of the local withdrawal outcome. Apply T-17B locally to the target of an admitted replacement. A replacement that fails admission leaves its target available.

**Removal.** Remove all remaining code, configuration options, active storage schema, workers, and tests for pending withdrawals and held replacements. Remove the hold, deadline, promotion, and restart recovery paths and the obsolete withdrawal settings from the config and CLI documentation. On upgrade, discard obsolete pending requests and held replacements without replaying or publishing them. Preserve already-filed articles and ordinary history and delivery state.

**Verification.** Exercise `TAKETHIS` and `IHAVE` and confirm `239 <message-id>` and `235` respectively. Check retrieval and downstream delivery when the target is withdrawn locally, left available because the key fails, or missing. Check ordinary admission of a later target and verify that a replacement rejected at admission leaves the target available. Verify that an upgraded site resumes ordinary intake and delivery without replaying pending requests or publishing previously held replacements.

### T-19 · Resume useful work after abrupt interruption

**Status** Merged as `1c04c85`. Integrated tests passed for SIGKILL recovery during intake and delivery of surviving queued work. Linux tracing measured 3 reads and 76 bytes for cycbuff reopen and 4 reads and 8,348 bytes for queue reopen, unchanged as older retained data grew with the active tails fixed.

**Stories** US-01, US-05, US-08, US-09. **Prerequisites** T-12, T-15.

**Acceptance criteria.** Integrate the spool and queue recovery paths from T-06 and T-10 at daemon startup. Preserve surviving work and resume fresh acceptance by inspecting active write regions and queue tails. Allow the roughly one-second best-effort loss target and history that still remembers a lost body.

**Verification.** Stop the server abruptly during active ingest with one peer offline. After restart, verify new ingest, delivery of surviving queued work, and safe handling of IDs with absent bodies. Seed partial tails for deterministic coverage. Keep the active write regions and queue tails fixed while increasing older retained data, and verify that recovery reads do not grow with that data. T-25 measures restart time and observed loss under load.

### T-20 · Rotate TLS material during operation

**Status** Merged as `f51c4de`. Integrated fingerprint tests passed for manual and scheduled rotation and rejection of a mismatched pair. The Apache installed-event example passed shell syntax and copy checks.

**Stories** US-01, US-02, US-13, US-15. **Prerequisites** T-02, T-05.

**Acceptance criteria.** Reload a configured certificate and private key pair on `gonn reload` and check them at least daily. Activate a valid pair for new connections and keep serving with the last valid pair if replacement material is invalid. Document initial copying from Apache `mod_md` and a renewal hook using its installed event.

**Verification.** Observe fingerprints on new TLS connections after explicit and scheduled reload. Exercise a mismatched key while the old pair is in service. Review the Apache example against the documented installed-event workflow.

### T-21 · Prove operator-managed relay against stock INN

**Status** Merged as `fa37e14`. The [stock INN fixture](inn-relay/README.md) passed independently on the integration branch with INN 2.7.3 and stunnel 5.74. It verified both relay directions, the MIME crosspost, offline-peer isolation, and the `Distribution` and `Supersedes` policies with gonn NNRP disabled.

**Stories** US-01–US-15. **Prerequisites** T-16, T-19, T-20.

**Acceptance criteria.** Record a reproducible stock INN fixture with a TLS tunnel on the INN side. Configure INN to accept a feed from peer `gonn`, using `gonn` as the outbound login from gonn to INN. Configure the reverse feed separately. Demonstrate core transit with NNRP disabled and operator-managed subscriptions.

**Verification.** Record the INN version, endpoints, and transfer observations. Exchange articles in both directions, observe authentication and wire dispositions, and verify one crosspost through storage and forwarding. Exercise an offline downstream and confirm a healthy downstream progresses. Review the `Distribution` policy against the observed transfers. T-21B covers local withdrawal under revised US-12.

### T-21B · Verify revised US-12 against stock INN in auth mode

**Status** Verified on 2026-11-30 against `891c41c`. The [stock INN fixture](inn-relay/README.md#t-21b-local-withdrawal-parity) recorded matching local outcomes in all ten cases with INN 2.7.3 and stunnel 5.74. INN acknowledged every cancel and superseding article relayed by gonn.

**Stories** US-12. **Prerequisites** T-18B, T-21.

**Acceptance criteria.** Update the stock INN relay fixture to exercise `docancels` set to `auth`. Replace its assertions and instructions for the superseded policy. Record the INN version, configuration, and observed outcomes on both servers.

**Verification.** Feed equivalent cancel and `Supersedes` sequences to each server with controlled arrival order. Observe local target availability on each site for an early request followed by its target, an unlocked target with a different group set, and locked targets with a matching, missing, or nonmatching key. Separately verify ordinary transit of cancel articles and filing and relay of admitted replacements under their own Message-IDs, regardless of the local withdrawal outcome.

## Stage 1B · Peer self-service

### T-22 · Authorize peer subscription management over HTTPS

**Status** Merged as `b7c9142`. The integrated suite passed for peer-scoped HTTPS Basic authentication, credential rotation and revocation, rejection on plaintext and transit, and shared TLS certificate rotation.

**Stories** US-13, US-16. **Prerequisites** T-04, T-20, T-21.

**Acceptance criteria.** Use HTTP Basic on the HTTPS management service. Grant the primary transit login and dedicated peer-management accounts access to their own peer. Implement `gonn peer user add <peer> <username>` and related account operations. Dedicated identities confer only subscription-management access. Use the site's certificate reload behavior.

**Verification.** Provision and revoke a dedicated identity through the CLI. Verify that both valid credential kinds can access their own protected peer resource, that cross-peer and plaintext requests fail, and that dedicated credentials fail transit authentication.

### T-23 · Save peer subscriptions with conditional REST updates

**Status** Merged as `fd5aa39`. Integrated HTTPS tests passed for concurrent conditional saves, stale administrator edits, persisted policy, and preserving existing queued work while new arrivals use the winning edit.

**Stories** US-09, US-16, US-17. **Prerequisites** T-09, T-10, T-22.

**Acceptance criteria.** Expose a documented read and update resource for the authenticated peer's requested, allowed, and effective subscription. Publish a strong ETag for the current representation and require its value in `If-Match` for updates. Reject missing and stale preconditions with appropriate HTTP replies. Use daemon serialization and atomic file replacement for peer writes, retaining the existing per-file recovery rule and fixed enqueue-time policy.

**Verification.** Use direct HTTPS calls to reject a missing precondition and then a stale save after a successful update. Use two clients with the same ETag and coordinate overlapping updates with different requests. Verify exactly one succeeds and that the resulting API response on a fresh read, persisted request, effective policy, and routing for new arrivals all reflect the winning edit. Exercise an admin limit change during editing and verify that existing queued work keeps its original selection.

### T-24 · Bundle the subscription app in the executable

**Status** Merged as `9453ab2`. The integrated Go suite and Vitest passed, the Vite rebuild matched the embedded assets, and Chrome verified browser saves and stale-edit recovery from the isolated executable with direct HTTPS readback.

**Stories** US-01, US-16, US-18. **Prerequisites** T-23.

**Acceptance criteria.** Build a TypeScript app with Vite and embed the production assets in the gonn executable. Provide peer login, subscription viewing and editing, and a way to reload after a stale-save conflict. Use the same REST resource as direct clients.

**Verification.** Cover save and conflict behavior with Vitest. Build the app and the executable, then serve the app from a directory containing only the binary and runtime site files. Save in the browser and observe the change using the direct API.

### T-25 · Verify the complete transit release

**Status** Merged as `fe88be7`. The [release fixture and manual load procedure](inn-relay/README.md#t-25-complete-transit-release) passed independently on the integration branch. Stock INN relayed after both API and Chromium changes from a binary-only install. In the Linux SSD-backed VM rerun, 2,250 articles were acknowledged at 150 articles/s, restart reached the control socket in 9.3 ms, and 2,251 articles including a fresh arrival reached the restored peer newest first with zero acknowledged loss.

**Stories** US-01, US-02, US-08, US-09, US-16–US-18. **Prerequisites** T-21, T-24.

**Acceptance criteria.** Verify authenticated relay and peer subscription management together from a clean single-binary install. Document the manual load and restart smoke procedure and record the operator's result when the procedure runs on a Linux host with local SSD storage.

**Verification.** Repeat the INN fixture after a peer edit through REST and through the app. Verify that a requested group outside the admin limits stays out of the effective subscription and that queued selection stays fixed. In the manual load smoke test, check sustained ingest and fan-out with an offline downstream, then abrupt restart and newest-first catch-up. Record throughput, observed restart time, available backlog, and any loss observed. The load run stays outside the automated suite.

## Stage 2 · Authenticated NNRP

### T-26 · Enable the separate authenticated reader service

**Status** Merged as `45efe8e`. The integrated suite passed for dedicated reader authentication, identity isolation, live listener configuration, and transit delivery with readers disabled.

**Stories** US-01, US-13, US-19. **Prerequisites** T-25.

**Acceptance criteria.** Expose a separately enabled TLS NNRP service and manage dedicated accounts and group access through `gonn user`. Honor global and per-account disable settings. Separate transit and subscription identities from NNRP authentication. Keep the transit service usable while NNRP is disabled.

**Verification.** Check daemon startup and listener configuration, and exercise reader login over the protocol with an enabled and a disabled reader and with transit and subscription credentials. Verify the transit listener still accepts transfers when NNRP is off. Manual client interoperability follows at T-29.

### T-27 · Assign stable per-group article numbers

**Status** Merged as `c5f4014`. The integrated suite passed for transit-era backfill from complete filed memberships, stable crosspost numbering, and preserved gaps and high-water marks after restart and expiry.

**Stories** US-05, US-10, US-19, US-20. **Prerequisites** T-26.

**Acceptance criteria.** Build a persistent group index for retained transit-era articles using complete filed group memberships. Assign increasing per-group numbers in arrival order and continue numbering new arrivals. Preserve assigned numbers and gaps across restart and expiry.

**Verification.** Retain articles before reader activation, including a crosspost with different arrival positions in its two groups. Check its per-group numbers and their order through the group index. Reopen the site, run expiry, and ingest another article. Verify that surviving numbers stay fixed, gaps remain, and new numbers increase.

### T-27B · Browse permitted groups and overview

**Status** Merged as `be5f6ee`. The integrated suite passed for permitted discovery, counts and watermarks, ordered overview with complete headers, and expiry gaps.

**Stories** US-05, US-10, US-19, US-20. **Prerequisites** T-27.

**Acceptance criteria.** Use the group index to serve permitted group discovery and selection, counts and watermarks, article-number listings, and overview in article-number order. Permit stale overview until maintenance. Use complete header values where required even when the cache holds a prefix.

**Verification.** Use NNRP to browse transit-era articles and verify group counts, watermarks, and ordered overview ranges. Overwrite a body, run maintenance, and verify that overview drops the stale entry while preserving article numbers and gaps. Check required full header values across a cache boundary and confirm that hidden groups cannot be selected or discovered.

### T-28 · Retrieve retained articles under reader access rules

**Status** Merged as `fe1294b`. Integrated wire tests passed for numeric, current, and exact Message-ID retrieval, policy-filtered local Xref, intact crossposts, and unavailable withdrawn or overwritten articles.

**Stories** US-12, US-19, US-21. **Prerequisites** T-27B.

**Acceptance criteria.** Authorize numeric, current-article, and direct Message-ID retrieval consistently with overview and group access. Allow direct lookup of a crosspost when any filed group is allowed and preserve its full `Newsgroups` header. Emit local `Xref` where applicable. Return withdrawn or overwritten articles as unavailable.

**Verification.** Exercise reader commands with a visible crosspost, an article filed only in inaccessible groups, a withdrawn item, and a stale token. Check that lookup by Message-ID cannot bypass group access and returns the same body as permitted numeric lookup.

### T-29 · Verify reader interoperability manually

**Status** Merged as `face7ef`. The [stock tin and direct NNRP fixture](reader-smoke/README.md) passed independently on the integrated Linux build. Tin 2.6.5 authenticated over verified TLS, browsed permitted groups, opened both transit-era bodies, and reported an expired selection as unavailable. The direct transcript confirmed access rules and preserved numbers after expiry.

**Stories** US-19–US-21. **Prerequisites** T-28.

**Acceptance criteria.** Record login, discovery, overview, and retrieval results for tin on the integrated reader release. Record direct NNRP verification of access and retrieval.

**Verification.** The operator uses tin to browse an allowed group, retrieve a crosspost and an article retained before NNRP was enabled, and observe unavailable bodies after expiry. Use an NNRP command transcript alongside tin for access checks and direct Message-ID retrieval. Record the tin version and observed results.

## Stage 3 · NNRP posting

The approved release scope is authenticated posting through T-30 and the scoped T-32 gate, followed by local main integration and a build. Ownership and site-generated withdrawal keys are deferred in T-31, T-31B, and T-31C.

### T-30 · Inject authenticated reader posts

**Status** Merged as `e614acb`. Integrated wire tests passed for ordinary authenticated MIME posting, one retained crosspost with stable per-group numbers and one delivery per eligible peer, and rejection without publication for disallowed submissions.

**Stories** US-04, US-05, US-09, US-19, US-20, US-22. **Prerequisites** T-29.

**Acceptance criteria.** Accept ordinary `POST` on the enabled authenticated reader service and validate every destination under the account's group rules. Default `crosspost-limit` to five and reject crossposts containing moderated destinations. Complete required injection headers and use the same history, storage, group index, and downstream queue as transit. Preserve accepted MIME and file each crosspost as one body. Reject reader-submitted cancel controls and superseding posts until the deferred owner authorization work is complete.

**Verification.** Submit MIME posts and rejected group combinations through `POST`. Verify one Message-ID and body, two local article numbers, one delivery to each eligible downstream, and no publication for denied, moderated, or over-limit submissions.

### T-31 · Record ownership and add Cancel-Locks on injection

**Stories** US-12, US-22, US-23. **Prerequisites** T-30.

**Acceptance criteria.** Add a gonn Cancel-Lock on local injection and preserve client-supplied locks. Associate the article with its authenticated owner and retain the data needed to generate its Cancel-Key for a configurable retention window, defaulting to 30 days and independent of history and body retention.

**Verification.** Publish through `POST` with a client lock. Read the article back and verify both the client lock and the site's lock. Verify through the ownership store that the authenticated owner and key-generation data survive restart and body expiry, and expire at the configured deadline.

### T-31B · Cancel an owned post through NNRP

**Stories** US-12, US-23. **Prerequisites** T-17B, T-31.

**Acceptance criteria.** For a qualifying cancel submitted through NNRP, authenticate the original owner, supply the matching site Cancel-Key, and apply the `auth` withdrawal rules from T-17B. Accept an eligible owner's request after body expiry while the ownership metadata is retained. Discard the local withdrawal request if the original's headers are unavailable.

**Verification.** Publish an article with a client lock and cancel it as its owner. Verify that the site key matches the site's independent lock and that the target becomes unavailable. Refuse the same request from another account. With a controlled clock, verify that an owner can submit a request after body expiry within the metadata window and that unavailable target headers cause the local withdrawal to be discarded without queuing. Verify that the site ceases to supply a key when the ownership metadata expires.

### T-31C · Supersede an owned post through NNRP

**Stories** US-12, US-22, US-23. **Prerequisites** T-18B, T-31B.

**Acceptance criteria.** Authenticate the original owner and generate the matching key for the original article. Use T-18B for replacement admission and local withdrawal. Give an admitted replacement its own owner association and new Cancel-Lock derived from its own Message-ID.

**Verification.** Supersede through `POST` as the owner and verify withdrawal of a retrievable original, publication of the replacement, and a new site lock. Repeat with unavailable original headers while ownership metadata is retained and verify that the replacement is still published. Reject an equivalent request from another account and verify that the original remains available and no replacement is published. Cancel the successful replacement as its owner.

### T-32 · Verify the posting release

**Status** Merged as `d944508`. The [tin-to-INN posting fixture](inn-relay/README.md#t-32-ordinary-posting-release) passed independently on the integrated Linux build. Both posts arrived once, the MIME crosspost kept one body and stable group numbers, and rejected posts left no publication. The release candidate also passed the scoped reader and transit gates.

**Stories** US-19–US-22. **Prerequisites** T-30.

**Acceptance criteria.** Record a complete post, read, and forward journey through the integrated server. Verify the existing reader and transit behavior with posting enabled.

**Verification.** Run the manual posting smoke test using an existing newsreader and the INN feed fixture. Check authenticated input, stable per-group numbering, and downstream receipt. Include the negative access and crosspost-limit cases. Recheck the reader and transit gates on the release candidate.

## Shared-code conflicts

These are edit conflicts, separate from behavior dependencies. Coordinate at dispatch time and serialize tickets where the actual files overlap.

| Shared area | Tickets likely to edit it | Coordination |
|---|---|---|
| Command entry, startup, configuration and reload | T-01–T-06, T-09, T-12–T-16, T-20, T-22–T-24, T-26 | Merge the initial entry point and control socket first. Keep command handlers in their owning modules. Serialize additions to shared dispatch, configuration or bootstrap files if they overlap. |
| Transit admission, NNTP session state and accepted-article hooks | T-05, T-07, T-08, T-10–T-12, T-11B, T-11C, T-16–T-19, T-17B, T-18B, T-30–T-31, T-31B, T-31C | Agree on the shared admission and routing contracts through T-07 and T-10. Serialize changes that touch the same state transitions or article acceptance path. |
| SQLite schema, cycbuff state and expiry | T-06, T-06B, T-07, T-10, T-13–T-19, T-17B, T-18B, T-27, T-27B, T-28, T-30, T-31, T-31B, T-31C | Coordinate migrations in a single ordered sequence. Serialize changes to token validity, lifetime state and schema while allowing independent protocol or CLI work in separate files. |
| Peer config and effective-policy publication | T-04, T-09, T-12, T-22, T-23 | Use the daemon's shared writer and effective snapshot. Changes to identity YAML or subscription activation serialize if they edit the same transaction boundary. |
| Certificate publication and listener wiring | T-05, T-11, T-20, T-22, T-26 | Share certificate reload for inbound services and keep outbound certificate verification with the peer dialer. Serialize shared listener wiring edits. |

## Notes

- The proposed plan permits separate feature work once its prerequisites are merged. The release checkpoints deliberately preserve the sequence of transit, reader, and posting service delivery.
- The operator-provided INN 2.8.0 (20261127 prerelease) NNRP endpoint is `192.168.1.10:1119`, using STARTTLS and a self-signed certificate for `server.local`. It is available for Stage 2 comparisons and injection smoke tests. The `gonn` account uses `RPIN` access limited to `local.*`. Supply test passwords separately.
- The `gonn` account authenticated over STARTTLS and submitted a synthetic, previously uninjected `local.test` article with `IHAVE`. INN returned `335` for the offer, `235` after transfer, and `220` on readback. This endpoint advertises `IHAVE` for NNRP injection. T-21 still needs the INN transit fixture to prove relay of already-injected articles and streaming. Pin its INN version and use the INN-side TLS tunnel approved in the stories. [INN reader access flags](https://www.eyrie.org/~eagle/software/inn/docs/readers.conf.html#ACCESS-GROUP-PARAMETERS)
- The automated NNRP checks proposed here use direct protocol exchanges for server behavior. Client interoperability and performance remain operator smoke tests.
