# ADR 0001: Submissions to moderators are wrapped by default

Accepted 2026-12-15 by the operator. Amended 2026-12-19 by [ADR 0002](done/../../../2026-12-19-moderator-mail-headers/adr/0002-plain-submissions-from-the-site.md): plain submissions now come from the site, with the poster in `Reply-To` and `X-Original-From`.

## Context

RFC 5537 section 3.5.1 gives two ways to mail a reader's post to a moderator. Wrapped, the mail holds the whole post as `application/news-transmission`. Plain, the post itself becomes the mail. The RFC calls the wrapped form technically better, but says many moderators cannot deal with it, and that it SHOULD NOT be used unless the moderator is known to handle it.

Since then, mail has become stricter about senders. A plain submission carries the poster's `From` but comes from gonn's mail server. A mail provider may refuse it, and the moderator's provider may treat it as forged.

## Decision

gonn wraps submissions by default. Each moderated group has an option to use plain mail instead.

This departs from a SHOULD NOT of the RFC, knowingly. The wrapped form is the better one, and the default encourages moderators to support it.

## Consequences

- A moderator whose software cannot read the wrapped form may miss posts, although the reader was told the post was sent. The operator has to ask the moderators, or watch for posts that never appear, and switch such groups to plain.
- The handbook and "Differences from INN" name the default and the option; INN sends plain mail.
