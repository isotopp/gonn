# Code review

Reviewed on 2026-12-17: `790d49f` against the starting commit `a7d503b`, by two reviewers who had not worked on the epic. The fixes are on the branch `web-versions/review`.

## Standards

| Finding | What became of it |
|---|---|
| `internal/publicdocs` was in the layer of packages the daemon may import, although only tests use it. | Fixed: it is in the layer `tests`. |
| Two diagrams below one heading got the same picture, without a complaint. `docs/` has only one diagram so far. | Fixed: the second one is refused, with the advice to give it a heading of its own. |
| The search for secrets read only `docs/`, not every published handbook. | Fixed, see Spec. |
| It was not recorded that `make vulncheck` ran after goldmark came in. | Run on 2026-12-17: no vulnerabilities found in what gonn calls. |
| README: the sentence about Node.js seemed to be about the handbook pages. | Fixed. |
| T-02, T-06 and T-07 changed the reference but left the handbook to T-08, although both belong in the commit of the feature. | Left. The approved plan had a ticket for the handbook, and the merged result is complete. |
| The rules for additive changes are in `management-api.md` and in `reader-api.md`. | Left. The authors of peers' tools and of newsreaders each read only one of them. |
| `replyWith` and its test each have a switch over the types of answers. | Left. The test must not take its list from the code that it checks. |
| `link.Title` in `internal/handbooks` holds a path until the titles are known, and `pictureAttribute` a file and later a URL. | Left. Comments say so, and the first is only used while the pages are made. |

## Spec

| Finding | What became of it |
|---|---|
| US-05: the checks of US-04 did not apply to a further handbook outside `docs/`. A private key in it would have been published. | Fixed: the search goes through the list of published handbooks. |
| US-04: outside URLs and mail addresses, names such as `news.mycompany.me` were not found, since their last part was not on the list. | Improved: about 50 more endings are on it, all that cause no false alarm in `docs/`. `.sh`, `.md`, `.pl` and `.to` stay out, because scripts, pages and newsgroups end like that. The search is a net, not a proof; `docs/README.md` says so. |
| README and Node.js, as above. | Fixed. |

## Found earlier, fixed here

While gonn stops, a new request to the readers' interface got plain text, where `reader-api.md` promises JSON with the code `unavailable`. It gets that now. By ADR 0001 this is a correction and keeps `v1`.

## Left for later

What the record of `v1` does not see: error codes per call (it has them per interface), query options, headers, limits, and the meaning of values. A person who changes these has to think of the promise. The ADR names the kinds of change.
