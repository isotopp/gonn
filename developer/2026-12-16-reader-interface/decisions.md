# Decisions for review

On 2026-12-16 the operator left for a while with these rules: run to the end of the plan, make decisions and record them for later review and patching, merge into `main`, and **keep the worktrees and branches**. `main` is merged into this branch, and this branch into `main`, only after the epic `article-store` has landed there. Work that is independent need not wait.

Each entry says what was decided, why, and how to change it.

| No. | Ticket | Decision | Why | To change it |
|---|---|---|---|---|
| D-01 | T-01 | A missing `nnrp/` is not an error: the site has no accounts, message or moderators list. | `peers/` works the same way. The reference warns about a wrong `paths.nnrp`. | Check the directory at the start of the daemon |
| D-02 | T-01 | The ticket's worktree and branch were removed after the merge, before the rule to keep them. | Nothing is lost: all its commits are in the merge `ae5886a`. | `git branch reader-interface/T-01 d14cfb2` |
| D-03 | T-03 | T-03 does not wait for the whole epic `article-store`. It starts from the merge of that epic's T-06 (`ad8e770`), which puts article metadata behind an interface. | That is the part T-03 moves. As the commits are the same, git does not see them as a conflict later. | – |
| D-04 | T-02 | `web.peers` is on by default, also when it is missing in `site.yaml`; `web.readers` is off. | Switching the listener on gives the peers' app, as before. | `defaultConfig` in `internal/site/site.go` |
| D-05 | T-02 | With both apps off, the listener still runs, says at `/` that nothing is offered, and serves `/metrics`. | A site may want only the metrics over HTTPS. | – |
| D-06 | T-02 | `gonn stats` (`management HTTPS`, JSON `management_https`), logs and the handbook still say "management listener". | The ticket names settings and paths only, and scripts may read the JSON. | Rename in a small change of its own |
| D-07 | T-09 | Threads with the same subject are joined, also when each has references of its own. A weekly posting so becomes one row in the menu. | RFC 5256 says so, and nn groups by subject as well. | `joinSubjects` in `internal/threads` |
| D-08 | T-09 | Of a very long `References` list, the first ID and the last 29 count. | It bounds the cost of hostile articles. | `maxReferences` in `internal/threads` |
| D-09 | T-05 | Databases of accounts that are not in `readers.yaml` are deleted at the start. Without the file nothing is deleted; with a file that names no accounts, all are. | The file says who has an account. A missing one may be lost or misplaced. | `cmd/gonn/user_databases.go` |
| D-10 | T-05 | If `metadata.sqlite` is replaced by an empty or older one, gonn gives out article numbers again, and new articles may look read. gonn does not notice; the backup chapter says what to do. | Noticing needs a mark of the metadata database in each user's file. | Store such a mark and drop read marks when it differs. Worth asking again now that the article store is replaced. |
| D-11 | T-08 | If one call names an article in several lists, the last of read, unread, selected, later wins. | "Finish the group, but keep these" is then one call, and in doubt an article is shown once too often. | `prepare` in `internal/userdb/marks.go` |
| D-12 | T-08 | What lies below a group's low number counts as read, also if it was unread when it expired. | It is gone, and one range is enough for it. | – |
| D-13 | T-08 | One call takes at most 100,000 ranges and 10,000 selected or later articles; an account at most 10,000 groups. | The calls come from a browser. 100,000 ranges took 115 ms. | Constants in `internal/userdb` |
| D-14 | T-04 | When HTML becomes text, web, mail and news addresses follow their label: `label <https://…>`. Other schemes give the label only. | Without the address many HTML-only posts are useless, and a label cannot hide where it leads. | `internal/articletext/html.go` |
| D-15 | T-04 | `golang.org/x/text` is v0.45.0, the latest (asked for by the operator on 2026-12-16; it was v0.43.0 from the module cache). | `make check`, `make vulncheck` and a minute of fuzzing the decoder pass with it. | `go get golang.org/x/text@latest`, then vendor |
| D-16 | T-03 | `reader.enabled` is checked by NNRP only; the reader core knows no switches. | US-03: an account works for whichever interface is on. | – |
| D-17 | T-03 | Settled on 2026-12-16: the comparison with INN ran against the build before the epic (`ba87992`) and against `d8c7358`, which has T-03. Both: 241 passed, 0 failed, the same 17 known differences ([report](reports/inn-comparison.md)). | The operator started INN and allowed changes in `~/gonn-conformance`. | The old build and site are in `~/gonn-conformance/backup` as `gonn-ba87992` and `site-ba87992` |
| D-18 | T-06 | An account has at most 50 web sessions; one more ends the one unused for the longest time. | It bounds what logins can store, and nobody has 50 devices. | `MaxSessions` in `internal/userdb` |
| D-19 | T-06 | The peers' and the readers' web logins share four places for password hashes. | Each hash takes 64 MiB, so the bound has to hold for both together. | `maxHashes` in `internal/weblogin` |
| D-20 | T-06 | `web.trusted-proxies` is one text with commas and refuses networks of all addresses. It also counts for the peers' login. | A list that trusts everybody lets each client invent its address. | `internal/site/proxies.go` |
| D-21 | T-06 | Successful web logins are not logged; failed ones are, as `web-reader`. | As in the other services. | – |
| D-22 | T-07 | The version of the list of groups is made from the visible groups. A group that gets hidden changes it. | A client with an old list gets `409` and cannot drop a group it no longer sees, and learns nothing about hidden ones. | `internal/readerapi` |
| D-23 | T-07 | A user cannot unsubscribe from a group he may not see now; it comes back with the right. | US-07. The answer may not name it. | – |
| D-24 | T-07 | `PUT /settings` changes only the names it has; `null` removes one. Two devices: the last change wins. | Settings are small and rarely changed. | Give them a version like the groups |
| D-25 | T-11 | An attachment goes out as `application/octet-stream` to save, whatever type it claims. Only a PNG, JPEG, GIF or WebP whose bytes fit can be shown. | Articles come from strangers, and the peers' app has the same origin. | `internal/readerapi/data.go` |
| D-26 | T-11 | `Newsgroups` and `Followup-To` are shown as posted, also when they name a group hidden from the account; `Xref` and gonn's own fields name visible groups only. | NNRP does the same. | – |
| D-27 | T-11 | The browser may keep an article, but asks gonn each time whether it is still good. | A cancel or a lost right counts at once; only the transfer is saved. | – |
