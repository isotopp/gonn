# Moderator mail headers

Approved by the operator on 2026-12-19, in advance and as a whole set: the operator agreed the design in the conversation ("build as proposed") and pre-approved these stories and the tickets derived from them, so neither was shown before the work.

## Problem statement

gonn mails a reader's post to a moderated group to the group's moderator, in one of two forms ([ADR 0001 of the moderated-groups epic](../../done/2026-12-15-moderated-groups/adr/0001-wrapped-submissions-by-default.md)):

- **Wrapped**, the default: gonn's own mail from `mail.from`, with the post inside as `application/news-transmission`. A moderator who answers the mail writes to the site, not to the poster.
- **Plain**: the post itself becomes the mail, with the poster's `From`. The site's mail server sends it and signs it, if at all, for the site's domain. The mail then fails DMARC whenever the poster's domain publishes a policy, and domains with `p=reject` or `p=quarantine` have it refused or filed as spam. Posters from such domains vanish without a trace: the reader got `240`, and the moderator never sees the post.

Moderators need plain mail when their software cannot read the wrapped form. So plain must reach them, and both forms must let a moderator answer the poster.

Sources: the operator's decisions of 2026-12-19; RFC 5322 sections 3.4 and 3.6.2; RFC 2047; RFC 5537 section 3.5.1; RFC 7489 (DMARC) section 3.1. [ADR 0002](adr/0002-plain-submissions-from-the-site.md) records the decision for plain mail.

## Out of scope

- Looking up the DMARC policy of the poster's domain. Plain mail is always rewritten.
- Signing mail with DKIM in gonn. The site's mail server signs mail from its own domain.
- New settings, and changes to the JSON interfaces. The forms stay `wrapped` and `plain`.
- Changes to the wrapped form beyond `Reply-To`: its `From` stays `mail.from`.
- Checking that a poster's `From` belongs to the reader.

## Definition of done

- Each criterion has the evidence it names, in package tests of `internal/moderators` and, where the mail leaves the reader service, in `internal/reader`. No new daemon tests.
- `make check` passes on the merged result.
- The handbook, the reference and the moderator handout describe the mail as it is; `internal/publicdocs` and `internal/handbooks` tests pass.

<a id="us-01"></a>

## US-01 · A moderator answers the poster of a wrapped submission

As a moderator who receives wrapped mail, I can answer the poster with my mail program's Reply.

- A wrapped mail has a `Reply-To` field. It holds the addresses of the post's own `Reply-To` if that field is present and parses as an address list, and the addresses of the post's `From` otherwise.
- The field is written by gonn from the parsed addresses, never copied from the post: a display name is quoted or encoded (RFC 2047) as needed, the field holds no raw 8-bit byte, and a crafted header in the post cannot add a recipient or another field.
- A long field is folded so that no line of the mail is longer than 78 characters.
- Nothing else of the wrapped mail changes: `From` is `mail.from`, and the body is the post as before.

**Completion evidence.** Package tests: a post with `Reply-To`, one with `From` only, one whose `Reply-To` does not parse, a display name with quotes and one with characters outside ASCII, a `From` with several addresses, and a post whose header tries to smuggle a line break into the field.

<a id="us-02"></a>

## US-02 · A plain submission passes DMARC

As an operator whose moderators need plain mail, I want their mail delivered whatever the poster's domain publishes.

- A plain mail has `From: "<name> via <path-identity>" <mail.from>`. `<name>` is the display name of the first address of the post's `From`, or that address itself if it has none; `<path-identity>` is the site's.
- It has `Reply-To` as in US-01, and `X-Original-From` with the addresses of the post's `From`, both written from the parsed addresses.
- The post's own `From`, `Reply-To` and `X-Original-From` fields are removed, also when folded over several lines. A poster cannot set `X-Original-From`.
- All other fields and the body stay as the post has them, in their order, and `To` is added if the post has none, as before.
- The rewriting is the same for every post, also one whose `From` is `mail.from`.
- The envelope sender stays `mail.from`.

**Completion evidence.** Package tests of the plain mail: the three fields for a post with and without `Reply-To`; display names with quotes and outside ASCII; a folded `From`; a post with its own `X-Original-From`; a post whose `From` is `mail.from`; the other fields and the body byte for byte. A test in `internal/reader` that the mail the submitter gets carries the site's Path identity in the name.

<a id="us-03"></a>

## US-03 · Operators and moderators know what the mail holds

As an operator, and as a moderator, I know what each form carries and what to do with it.

- [ADR 0002](adr/0002-plain-submissions-from-the-site.md) records the decision: why plain mail is rewritten, why always, why `X-Original-From`, and what that costs the moderator.
- The moderator handout says that Reply answers the poster in both forms, and that for plain mail the post's `From` is in `X-Original-From` and must replace `From` before the post is published, together with removing the mail servers' fields.
- Chapter 7 ("Wrapped or plain mail") describes both forms as they are, and no longer warns that plain mail fails DMARC. It says that the moderator's software must restore `From`, or approved posts show the site's address as their author.
- Chapter 15 and chapter 17 no longer say that the mail server sends plain mail under any `From` a reader writes.
- The reference's "Differences from INN" says that INN sends the post with the poster's `From`, and gonn's plain form the site's.

**Completion evidence.** The pages read as described; `internal/publicdocs` and `internal/handbooks` tests pass. A `grep` for "poster's `From`" and "DMARC" over `docs/` finds nothing that contradicts the new form.

## Notes

- **The moderator's extra step.** Software that publishes the mail's `From` as it is would make the site's address the author of every approved post. The handout asks the moderator to restore `From` from `X-Original-From`, a step of the same kind as removing the mail servers' fields, which it asks already. Google Groups and some list software use the same field name, so some tools may know it.
- **No installed base** of plain-mail moderators depends on the old form, so the change needs no compatibility note beyond the handbook and the changelog.
