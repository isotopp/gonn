# Posting identity and owner withdrawal

## Problem statement

Local posts need a usable Message-ID, the same posting-host trace that INN publishes with `addinjectionpostinghost` enabled, and a way for authenticated posters to withdraw or replace their articles. This epic resumes the ownership and withdrawal work deferred from the original posting release. [Original ownership story](../2026-11-29-gonn/user-stories.md#us-23--withdraw-or-replace-my-own-post) · [Deferred tickets](../2026-11-29-gonn/tickets.md#t-31--record-ownership-and-add-cancel-locks-on-injection) · [Glossary](../2026-11-29-gonn/GLOSSARY.md)

## Out of scope

- Retrofitting locks or ownership records to articles already injected.
- Adding a process identifier, a `logging-data` value, or a public posting account.
- Changing the admission policy for articles received through transit or adding moderated posting.

## US-01 · Identify locally injected articles

As a site operator, I can publish site-qualified Message-IDs when a reader omits the header or supplies a private or loopback IPv4 suffix.

- When a reader omits `Message-ID`, generate a unique ID using the site's configured `path-identity` as its domain.
- On local reader `POST`, replace only the part after `@` when it is a bare or bracketed IPv4 address in `127.0.0.0/8`, `10.0.0.0/8`, `172.16.0.0/12`, or `192.168.0.0/16`. Keep the part before `@` byte-for-byte. Preserve other valid supplied Message-IDs byte-for-byte.
- Use a fully qualified `path-identity` for generation and replacement. Report an actionable posting error when either operation needs a suitable name and the site lacks one.
- Use the published Message-ID for the `POST` response, history, retrieval, downstream delivery, and the site's withdrawal metadata. Apply duplicate detection to the published ID, including retries of a submission whose suffix was replaced.

**Completion evidence.** Post without an ID, with each affected address range, with a bracketed address, and with an unaffected ID. Verify that `POST`, article retrieval, and downstream delivery agree on the published ID and that retrying with the original affected ID does not publish a second article. Post from Clean Express with its usual loopback Message-ID and verify acceptance and the published suffix.

## US-02 · Publish the posting host and complaints address

As a reader or downstream operator, I can identify the client host that submitted a local post and find the site's complaints address when configured.

- For an authenticated reader submission, use the client address observed on the NNTP connection. Use its reverse-DNS hostname when available and suitable for the header, with the numeric address as fallback.
- Add the hostname or numeric address after `.POSTED.` in `Path`. Add a quoted `posting-host` attribute to `Injection-Info` with the hostname and address when the hostname is available, or just the address otherwise.
- Expose a site-level `mail-complaints-to` setting through operator configuration. Publish the configured mailbox as the `Injection-Info` attribute and omit it when unset. Reject values that cannot be represented as a valid mailbox.
- Carry the trace through article retrieval and downstream delivery. A locally injected `.POSTED.<host>` diagnostic must survive forwarding without a second copy of the local site identity being added.

**Completion evidence.** Use authenticated `POST`, `HEAD` or `ARTICLE`, and an eligible downstream to verify the hostname and address-only forms, including IPv6, and the configured and unset complaints address.

## US-03 · Protect local posts with a site lock

As an authenticated poster, I can submit an article that carries a gonn-generated `Cancel-Lock` and retains any valid locks my newsreader supplied.

- Generate a SHA-256 lock for every locally injected reader article using its published Message-ID. Put the site's lock and any valid client lock values in a single `Cancel-Lock` header. Preserve the client values even when gonn replaces the Message-ID suffix. Publish the same lock values on retrieval and forwarding.
- Record the authenticated owner's association with the article and retain the information gonn needs to supply a matching key for a configurable period, defaulting to 30 days independently of body and history retention. The association and key issuance survive server restart.
- Release site-generated locks together with owner cancel and supersede support in US-04.

**Completion evidence.** Post with and without a client lock. Verify the resulting headers through NNTP and downstream delivery. Independently validate a key subsequently issued by gonn against the site's lock.

## US-04 · Cancel or supersede an owned post

As an authenticated poster, I can withdraw or replace a post I submitted through this site while its ownership metadata is retained.

- Require the authenticated owner for a reader-submitted cancel or supersede. Add a matching site `Cancel-Key` for the target, preserving valid client key values. Apply the existing local `auth` withdrawal rules and the existing destination rules for a replacement.
- Give an admitted replacement its own Message-ID, ownership association, and site lock.
- Allow an eligible owner to submit a withdrawal after body expiry while ownership metadata remains. Apply withdrawal locally only when the target's headers are retrievable.
- Reject a request from a different account and cease issuing a site key when the ownership period expires.

**Completion evidence.** Through authenticated NNTP, demonstrate owner cancel and supersede, a different account's refusal, and behavior after body and ownership expiry. Confirm the result through article retrieval and independently verify the emitted key on a downstream.

## Notes

- `path-identity` is already configurable and defaults to `gonn`. Operators set it to a site-controlled FQDN to use it for Message-ID generation and replacement. [Operator configuration](../../../README.md)
- INN's posting-host mode publishes the connection's client address in headers that can be forwarded. Its process ID serves a separate log-correlation purpose. [INN posting settings](https://www.eyrie.org/~eagle/software/inn/docs-2.7/inn.conf.html) · [INN posting code](https://github.com/InterNetNews/inn/blob/main/nnrpd/post.c)
- Replacing a supplied suffix deliberately departs from RFC 5537. Other injectors may publish the original ID, and a client that derives its own lock key from the submitted ID may need that original ID to reproduce the key. gonn's owner withdrawal uses the published ID and its own key. [RFC 5537 §3.5](https://www.rfc-editor.org/rfc/rfc5537.html#section-3.5) · [RFC 8315 §4](https://www.rfc-editor.org/rfc/rfc8315.html#section-4)
