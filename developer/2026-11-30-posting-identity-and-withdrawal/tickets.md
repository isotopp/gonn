# Posting identity and owner withdrawal tickets

Approved story set `ebf771243219ae461d6dfbc30801f862aa01d7e0`. Integration branch `codex/posting-identity-and-withdrawal` starts at the approved ticket plan commit `d7757db428ffece110e505f09df1abb1fe651f70`. [User stories](user-stories.md) · [Glossary](../2026-11-29-gonn/GLOSSARY.md)

## Definition of done

- Start each code slice with a failing behavior check through the interface named in its ticket. Verify NNTP behavior over authenticated TLS, configuration through the operator CLI, and forwarding against an eligible downstream. Use the metadata package interface for migration, rollback, and expiry behavior.
- Merge verified prerequisites before starting dependent work. After each code ticket merges, rerun its verification and `go test ./...` on the integration branch.
- Keep T-03 through T-05 on the integration branch until the T-06 release gate passes. Site-generated locks and owner cancel and supersede support ship together.
- Finish with the specialization workflow review of the integrated diff from the recorded starting commit.

## T-01 · Qualify Message-IDs on reader POST

**Status.** Integrated as `5e0a7af`. Authenticated NNTP and downstream fixtures verified suffix replacement, retention of other IDs, and duplicate handling. The full Go suite passed on the integration branch. The Clean Express smoke test is in T-06.

**Stories** US-01. **Prerequisites** none.

**Acceptance criteria.** Generate a unique site-qualified ID when a local reader omits `Message-ID`. For a bare or bracketed IPv4 suffix in the four ranges named in US-01, replace only the suffix with the FQDN configured in `path-identity`. Retain the supplied ID bytes for all other valid IDs. When generation or replacement needs a qualified site name, report a posting error that tells the operator which setting to update. Validate the final ID and use it consistently for reservation, filing, the `240` response, retrieval, and downstream delivery. A retry or another submission that resolves to an already accepted ID receives the ordinary duplicate rejection. Keep the existing `Injection-Date` decision based on which headers the reader supplied.

**Verification.** Through authenticated `POST`, verify missing IDs, all four rewritten ranges, a bracketed address, an unaffected public IPv4 address, an unaffected IPv6 address, and a DNS suffix with preserved case. Test an unqualified site name and repeated submissions using the original and the published IDs. Compare the ID in the success reply, `HEAD`, and the transferred article. Offer an article with a private-IP suffix through transit and verify that it retains its original ID.

## T-02 · Publish posting host and complaints address

**Status.** Integrated as `e7c74da`. The operator CLI, authenticated IPv4 and IPv6 posting, retrieval, downstream framing, and deterministic hostname cases passed. The full Go suite passed on the integration branch. The stock INN fixture was updated for the new trace and is part of T-06 verification.

**Stories** US-02. **Prerequisites** none.

**Acceptance criteria.** Add a top-level `mail-complaints-to` setting for a valid mailbox, configurable through `operator config set` and clearable with an empty value. Use the address observed on the authenticated NNTP connection for the posting trace. Use a suitable reverse-DNS hostname when available, with numeric IPv4 or IPv6 as fallback. Emit the posting-host diagnostic in `Path` and the quoted `posting-host` attribute in `Injection-Info`. Include the quoted `mail-complaints-to` attribute when configured. Forward the local injection trace with exactly one leading local site identity. Document the setting and the public client-host trace.

**Verification.** Exercise config set, show, clear, and invalid-value rejection against a running site. Through authenticated `POST` and retrieval, verify the hostname-plus-address form and the numeric-only fallback, including IPv6. Make hostname resolution in the fixture deterministic so verification works offline. Check that the downstream receives the same injection attributes and a single local `Path` prefix.

## T-03 · Record ownership and generate site locks

**Status.** Integrated as `dc0c80d`. The integrated suite verified the published Message-ID and merged lock values through authenticated POST, HEAD, and forwarding. It also verified account identity across rotation and restart, transactional rollback, and ownership expiry independent of the body and ordinary history.

**Stories** US-03. **Prerequisites** T-01.

**Acceptance criteria.** Generate an RFC 8315 SHA-256 lock for each locally injected reader article using its published Message-ID. Preserve valid client lock values in the same header field. Commit the ownership record and the information needed to issue the matching key as part of successful filing. Tie ownership to the authenticated account across credential rotation and daemon restart. A deleted account's replacement with the same login name must have a distinct ownership identity. Add the configurable ownership retention window, defaulting to 30 days from injection. Keep the window independent of body and history expiry, enforce the deadline during lookup, and expire old records. Upgrade existing site data without assigning ownership to earlier posts. Document the retention setting.

**Verification.** Through authenticated `POST`, retrieval, and forwarding, verify a site lock on posts with and without a valid client lock, including posts with rewritten IDs. Through the metadata interface, open an existing database, file and reopen a new ownership record, and verify that failed filing leaves no ownership record. Use a controlled clock to verify ownership availability after body and history expiry and its expiry at the configured deadline. Verify the relationship between the site lock and emitted key end to end under T-04 and T-05.

## T-04 · Accept an owner's cancel through reader POST

**Status.** Integrated as `16328be`. Authenticated NNTP and downstream fixtures verified owner cancellation, the site key and preserved client key, pending delivery suppression, account recreation refusal, restart and credential rotation, and separate body and ownership expiry. The full Go suite passed on the integration branch.

**Stories** US-03, US-04. **Prerequisites** T-03.

**Acceptance criteria.** Authorize a reader-submitted `Control: cancel` against retained ownership for its target. Add the matching site key to the same header field as any valid client keys. Give the cancel article its own published ID and site lock under T-01 and T-03. File and relay the cancel article through the ordinary control flow and apply withdrawal using the existing `auth` rules during filing. Accept an eligible owner's cancel after body expiry while ownership remains, and apply local withdrawal only when the target's headers are retrievable. Reject a different account and reject attempts to obtain a site key after ownership expiry. Continue rejecting unrelated reader control commands.

**Verification.** Post a target, retrieve its lock, then cancel through authenticated `POST`. Independently verify the key on the downstream copy and confirm that local retrieval and pending delivery reflect the withdrawal. Verify refusal from a second account and from an account recreated with the same login name. Verify successful cancellation after restart and credential rotation. Exercise an unavailable target body within the ownership window and an expired ownership record, and verify that an attempted local withdrawal with unavailable headers creates no pending action.

## T-05 · Accept an owner's supersede through reader POST

**Status.** Integrated as `d650de7`. The authenticated NNTP tests verified ownership and destination checks, local and downstream replacement, independent replacement locks, and behavior after body or ownership expiry. The release review added a wraparound guard and verified that a replacement refusal leaves the original retrievable. The full Go suite passed on the integration branch.

**Stories** US-03, US-04. **Prerequisites** T-04.

**Acceptance criteria.** Reuse owner authorization and key issuance for a reader-submitted `Supersedes`. Validate the replacement against the existing posting destination rules, assign its own published ID, owner record, and site lock, and apply existing local `auth` withdrawal during filing. An eligible replacement can be filed after the target body expires while ownership metadata remains. A refused or failed replacement leaves the target available if it was available before submission.

**Verification.** Submit a replacement as the owner and verify the site key against the original lock, retrieval and downstream receipt of the replacement, and withdrawal of the original. Verify the replacement's independent lock by canceling it. Exercise refusal for another account and for a disallowed destination, and verify the original remains retrievable. Exercise successful replacement of an expired body within the ownership window and refusal after ownership expiry.

## T-06 · Verify the integrated posting release

**Status.** Passed. Clean Express 1.0.6 (133) posted successfully to the live gonn test site, and stock INN accepted an exact replay of the retained article. The full Go suite and stock INN posting fixture passed after the [release review correction](code-review.md). The stock INN relay and withdrawal parity fixtures had already passed.

**Stories** US-01–US-04. **Prerequisites** T-02, T-05.

**Acceptance criteria.** Verify the integrated gonn release against a real Clean Express submission, authenticated NNTP retrieval, and delivery to an INN downstream. Record the observed `POST` result and the stored and forwarded headers for the rewritten Message-ID. Preserve the existing reader and transit behavior covered by the original posting and withdrawal release fixtures.

**Verification.** Set a qualified site identity and post a message from Clean Express with its normal loopback or private IPv4 suffix. Verify successful posting and consistent rewritten ID, trace, complaints address, and site lock through retrieval and INN delivery. Use authenticated wire sessions for owner cancel and supersede, and check independently emitted site keys and both local and downstream withdrawal. Run the existing posting and withdrawal interoperability fixtures and `go test ./...` on the integrated branch. Record the client and server versions and results with the epic.

**Recorded stock fixture evidence.** The Linux arm64 binary ran against Debian INN `2.7.3-1` and stunnel `3:5.74-2`. The posting fixture used tin `1:2.6.5~20250409-1` for the ordinary MIME post and crosspost. A separate authenticated NNTP wire session submitted `<owned-fixture@127.0.0.1>` and received `240 Article received <owned-fixture@posting.checkpoint.example.test>`. Gonn `HEAD` and the INN feed capture agreed on these headers.

```text
Message-ID: <owned-fixture@posting.checkpoint.example.test>
Path: posting.checkpoint.example.test!.POSTED.localhost.localdomain!not-for-mail
Injection-Info: posting.checkpoint.example.test;
 posting-host="localhost.localdomain:127.0.0.1";
 mail-complaints-to="abuse@checkpoint.example.test"
Cancel-Lock: sha256:s/pmK/3grrz++29ce2/mQydzJuc7iqHn1nqcJiQTPMc=
 sha256:CZowr77RASGu71T8QS93PviWDDOeaE7dAnVYQvvIc3g=
```

The same account superseded that article and then canceled the replacement. Both requests returned `240`, each corresponding target returned `430` locally, and INN removed both targets. The fixture independently hashed each forwarded site key and compared the result with its target lock. The relay run also passed the T-21B parity cases for both withdrawal forms.

**Recorded Clean Express evidence.** The user retrieved the live post through Clean Express 1.0.6 (133), and the gonn storage listing independently confirmed retention of the published ID. The configured live peer still had the article queued when checked. A separate Linux arm64 gonn relay submitted the exact retained article to isolated stock INN `2.7.3-1`. The fixture verified stock storage and compared the forwarded article byte for byte with the retained original.

```text
Message-ID: <8f0b84eb-9989-4534-9c4d-3e6edf7ff364@gonn.home.koehntopp.de>
Path: gonn.home.koehntopp.de!.POSTED.127.0.0.1!not-for-mail
Injection-Info: gonn.home.koehntopp.de; posting-host="127.0.0.1"; mail-complaints-to="usenet@gonn.home.koehntopp.de"
Cancel-Lock: sha256:WIhQXiykjnEU8DNZlMe87pU6Q+DzexvdpeTUYji5u9M=
```

## Shared code

T-01 and T-02 are functionally independent and both edit reader posting and article injection. Serialize them to keep the wire tests and header construction aligned. Merge T-02 before starting T-03 because T-02 and T-03 also touch site configuration and injection. T-03 through T-05 share the filing and reader admission path and run in dependency order.

## Notes

- Proposed retention setting `articles.owner-withdrawal-window` uses the existing duration convention. Clients interact with ownership through authenticated NNTP. Operator verification uses the configuration and expiry interfaces.
- The Clean Express check uses the actual client because a direct NNTP fixture can verify the wire protocol while missing how the client handles a changed Message-ID.
