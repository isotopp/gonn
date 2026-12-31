# ADR 0002: Plain submissions come from the site

Accepted 2026-12-19 by the operator. Amends [ADR 0001 of the moderated-groups epic](../../../done/2026-12-15-moderated-groups/adr/0001-wrapped-submissions-by-default.md), which defined the plain form as "the post itself becomes the mail". The wrapped default it set stays.

## Context

A plain submission carried the poster's `From`, but the site's mail server sent it. DMARC (RFC 7489) checks that SPF or DKIM passes for the domain in `From`. SPF passes for the envelope sender, `mail.from`, and the site's mail server signs only for the site's own domains. So the mail fails DMARC for every poster whose domain publishes a policy, and is refused or filed as spam where the policy is `p=reject` or `p=quarantine`. The reader got `240`, and the post never reached the moderator.

Mailing lists have the same problem and a common answer: the list sends the mail from its own address, with the author's name in the display name and the author's address in `Reply-To`. Mailman does this for authors from strict domains, after looking up their policy.

## Decision

A plain submission has:

- `From: "<name> via <path-identity>" <mail.from>`, with the poster's display name, or address, as `<name>`;
- `Reply-To` with the post's `Reply-To`, if it parses, or its `From`;
- `X-Original-From` with the post's `From`;
- every other field and the body as the post has them.

gonn rewrites every plain submission the same way, and looks up no DMARC policy. All three fields are written from parsed addresses; the post's own versions of them are removed.

Wrapped submissions get the same `Reply-To`, so that a moderator can answer the poster in both forms.

**Amended 2026-12-31 by the operator:** plain mail leaves out the fields that only mail needs: `Bcc`, `Sender`, `Return-Path`, `Authentication-Results`, `DKIM-Signature`, and all that begin with `Resent-`. No article needs them. A mail server that reads recipients from the header could send mail to the addresses in some, and a filter could take the mail for a forged one because of others. `To` and `Cc` stay: a post that also went out as mail has them, and the moderator should see that.

## Alternatives

- **Rewrite only for strict domains,** as Mailman does. Fewer mails would change, but gonn would need DNS lookups and the Public Suffix List to find the organisational domain, and a moderator would get two kinds of mail and need the extra step only sometimes.
- **Keep the poster's `From` and add `Sender`.** DMARC checks only `From`, so this changes nothing.
- **Keep the poster's `From`.** Posts from strict domains keep vanishing.

## Consequences

- Plain mail passes DMARC wherever the site's mail server is set up for `mail.from`'s domain.
- The moderator's software must put `X-Original-From` back into `From` before it publishes the post. Software that does not would publish the site's address as the author. The moderator handout says so; the field name is one Google Groups and some list software use as well, but no standard names one.
- Plain no longer means "every byte as the poster wrote it", for three fields and those left out. Wrapped still does.
- INN sends the post with the poster's `From`. The reference's "Differences from INN" says so.
