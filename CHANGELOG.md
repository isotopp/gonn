# Changelog

What changes for operators and users of gonn, newest first.

## v0.6.0 (not yet released): Moderator mail headers

[Epic](developer/2026-12-19-moderator-mail-headers/) · [Demo](developer/2026-12-19-moderator-mail-headers/demo.md)

### ⚠️ Action required

- **Moderators who get plain mail must restore `From` before they publish a post.** Plain mail now comes from your site, and the poster's `From` is in `X-Original-From`. Send those moderators the updated [handout](docs/handouts/moderators/approving.md); otherwise approved posts show your site's address as their author. Wrapped mail, the default, needs nothing.

### Features

- Mail to a moderator has `Reply-To` with the poster's address, so the moderator's Reply answers the poster, in both forms.
- Plain mail to a moderator comes from `mail.from` as `"<poster> via <your path identity>"`, as a mailing list sends it, so it passes DMARC whatever the poster's domain asks ([chapter 7](docs/handbook/07-groups.md#wrapped-or-plain-mail)).
- `gonn init` writes INN's sample moderators list to `nnrp/moderators`, with its comments ([chapter 10](docs/handbook/10-readers.md#moderated-groups)).
- Chapter 8 of the handbook has step-by-step recipes for peering with gonn and with INN, and a new [handout for INN sites](docs/handouts/peers/inn-peer.md).
