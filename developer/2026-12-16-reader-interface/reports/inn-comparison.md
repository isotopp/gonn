# Conformance run 37a1f07e91

Revision `70c51572b339`, run id `37a1f07e91`, 2026-12-17T01:20:52Z. 241 passed, 0 failed, 199 same, 20 differ, 0 deviate.

| Check | Result | Detail |
|---|---|---|
| auth: AUTHINFO capability before login | same | INN 101, gonn 101; want AUTHINFO listed (RFC 4643 section 2.1) |
| auth: MODE READER before login | DIFF | INN 200, gonn 201; want 200, 201 or 502 (RFC 3977 section 5.3) |
| auth: GROUP before login | same | INN 480, gonn 480; want 480 (RFC 4643 section 2.2) |
| auth: AUTHINFO PASS without USER | same | INN 482, gonn 482; want 482 (RFC 4643 section 2.3.2) |
| auth: AUTHINFO USER | same | INN 381, gonn 381; want 381 (RFC 4643 section 2.3.2) |
| auth: AUTHINFO PASS, wrong password | same | INN 481, gonn 481; want 481 (RFC 4643 section 2.3.2) |
| auth: AUTHINFO USER, second session | same | INN 381, gonn 381; want 381 (RFC 4643 section 2.3.2) |
| auth: AUTHINFO PASS, right password | same | INN 281, gonn 281; want 281 (RFC 4643 section 2.3.2) |
| auth: no AUTHINFO capability after login | same | INN 101, gonn 101; want AUTHINFO not listed (RFC 4643 section 2.2) |
| auth: no MODE-READER capability after login | same | INN 101, gonn 101; want MODE-READER not listed (RFC 4643 section 2.2) |
| auth: AUTHINFO USER after login | same | INN 502, gonn 502; want 502 (RFC 4643 section 2.2) |
| auth: AUTHINFO PASS after login | same | INN 502, gonn 502; want 502 (RFC 4643 section 2.2) |
| auth: never 480 to AUTHINFO, INN | pass | AUTHINFO replies 482 381 481 381 281 502 502 (RFC 4643 section 2.2) |
| auth: never 480 to AUTHINFO, gonn | pass | AUTHINFO replies 482 381 481 381 281 502 502 (RFC 4643 section 2.2) |
| LIST COUNTS at gonn: code | pass | 215, want 215 |
| LIST COUNTS at gonn: line format | pass | local.admin 0 1 0 y |
| LIST COUNTS at gonn: line format | pass | local.blocked 8 1 8 y |
| LIST COUNTS at gonn: line format | pass | local.moderated 4 1 4 m |
| LIST COUNTS at gonn: line format | pass | local.one 114 1 114 y |
| LIST COUNTS at gonn: line format | pass | local.test 10 1 10 y |
| LIST COUNTS at gonn: line format | pass | local.two 14 1 14 y |
| LIST COUNTS at INN: code | pass | 215, want 215 |
| LIST COUNTS at INN: line format | pass | local.admin 0 1 0 y |
| LIST COUNTS at INN: line format | pass | local.blocked 153 1 153 y |
| LIST COUNTS at INN: line format | pass | local.one 2037 1 2037 y |
| LIST COUNTS at INN: line format | pass | local.test 190 1 190 y |
| LIST COUNTS at INN: line format | pass | local.two 263 1 263 y |
| LIST COUNTS at INN: line format | pass | local.moderated 72 1 72 m |
| LIST COUNTS: shared groups listed alike | pass | gonn ["local.blocked" "local.one" "local.two"], INN ["local.blocked" "local.one" "local.two"] |
| LIST COUNTS local.* at gonn: code | pass | 215, want 215 |
| LIST COUNTS local.* at gonn: line format | pass | local.admin 0 1 0 y |
| LIST COUNTS local.* at gonn: line format | pass | local.blocked 8 1 8 y |
| LIST COUNTS local.* at gonn: line format | pass | local.moderated 4 1 4 m |
| LIST COUNTS local.* at gonn: line format | pass | local.one 114 1 114 y |
| LIST COUNTS local.* at gonn: line format | pass | local.test 10 1 10 y |
| LIST COUNTS local.* at gonn: line format | pass | local.two 14 1 14 y |
| LIST COUNTS local.* at INN: code | pass | 215, want 215 |
| LIST COUNTS local.* at INN: line format | pass | local.admin 0 1 0 y |
| LIST COUNTS local.* at INN: line format | pass | local.blocked 153 1 153 y |
| LIST COUNTS local.* at INN: line format | pass | local.one 2037 1 2037 y |
| LIST COUNTS local.* at INN: line format | pass | local.test 190 1 190 y |
| LIST COUNTS local.* at INN: line format | pass | local.two 263 1 263 y |
| LIST COUNTS local.* at INN: line format | pass | local.moderated 72 1 72 m |
| LIST COUNTS local.*: shared groups listed alike | pass | gonn ["local.blocked" "local.one" "local.two"], INN ["local.blocked" "local.one" "local.two"] |
| LIST COUNTS nothing.* at gonn: code | pass | 215, want 215 |
| LIST COUNTS nothing.* at INN: code | pass | 215, want 215 |
| LIST COUNTS nothing.*: shared groups listed alike | pass | gonn [], INN [] |
| LIST COUNTS local.blocked at gonn: agrees with GROUP and LIST ACTIVE | pass | "local.blocked 8 1 8 y", want "local.blocked 8 1 8 y" |
| LIST COUNTS local.one at gonn: agrees with GROUP and LIST ACTIVE | pass | "local.one 114 1 114 y", want "local.one 114 1 114 y" |
| LIST COUNTS local.two at gonn: agrees with GROUP and LIST ACTIVE | pass | "local.two 14 1 14 y", want "local.two 14 1 14 y" |
| LIST COUNTS local.blocked at INN: agrees with GROUP and LIST ACTIVE | pass | "local.blocked 153 1 153 y", want "local.blocked 153 1 153 y" |
| LIST COUNTS local.one at INN: agrees with GROUP and LIST ACTIVE | pass | "local.one 2037 1 2037 y", want "local.one 2037 1 2037 y" |
| LIST COUNTS local.two at INN: agrees with GROUP and LIST ACTIVE | pass | "local.two 263 1 263 y", want "local.two 263 1 263 y" |
| gonn: POST to a moderated group is taken for the moderator | pass | 240 Article sent to the moderator for approval <forwarded-gonn.37a1f07e91@conformance.test> |
| gonn: the post is not published | pass | 430 No article with that Message-ID <nil> |
| gonn: the mail goes to the address of INN's list | pass | local-moderated@localhost |
| INN: POST to a moderated group is taken for the moderator | pass | 240 Article received (mailed to moderator) |
| INN: the post is not published | pass | 430 No such article <nil> |
| INN: the post is not in the history | pass | false <nil> |
| NEWGROUPS 19700101 000000 GMT at gonn: code | pass | 231, want 231 |
| NEWGROUPS 19700101 000000 GMT at gonn: line format | pass | local.admin 0 1 y |
| NEWGROUPS 19700101 000000 GMT at gonn: line format | pass | local.blocked 8 1 y |
| NEWGROUPS 19700101 000000 GMT at gonn: line format | pass | local.moderated 4 1 m |
| NEWGROUPS 19700101 000000 GMT at gonn: line format | pass | local.one 114 1 y |
| NEWGROUPS 19700101 000000 GMT at gonn: line format | pass | local.test 10 1 y |
| NEWGROUPS 19700101 000000 GMT at gonn: line format | pass | local.two 14 1 y |
| NEWGROUPS 19700101 000000 GMT at INN: code | pass | 231, want 231 |
| NEWGROUPS 19700101 000000 GMT at INN: line format | pass | local.admin 0 1 y |
| NEWGROUPS 19700101 000000 GMT at INN: line format | pass | local.blocked 153 1 y |
| NEWGROUPS 19700101 000000 GMT at INN: line format | pass | local.one 2037 1 y |
| NEWGROUPS 19700101 000000 GMT at INN: line format | pass | local.test 190 1 y |
| NEWGROUPS 19700101 000000 GMT at INN: line format | pass | local.two 263 1 y |
| NEWGROUPS 19700101 000000 GMT at INN: line format | pass | local.moderated 72 1 m |
| NEWGROUPS 19700101 000000 GMT: shared groups listed alike | pass | gonn ["local.blocked" "local.one" "local.two"], INN ["local.blocked" "local.one" "local.two"] |
| NEWGROUPS 700101 000000 GMT at gonn: code | pass | 231, want 231 |
| NEWGROUPS 700101 000000 GMT at gonn: line format | pass | local.admin 0 1 y |
| NEWGROUPS 700101 000000 GMT at gonn: line format | pass | local.blocked 8 1 y |
| NEWGROUPS 700101 000000 GMT at gonn: line format | pass | local.moderated 4 1 m |
| NEWGROUPS 700101 000000 GMT at gonn: line format | pass | local.one 114 1 y |
| NEWGROUPS 700101 000000 GMT at gonn: line format | pass | local.test 10 1 y |
| NEWGROUPS 700101 000000 GMT at gonn: line format | pass | local.two 14 1 y |
| NEWGROUPS 700101 000000 GMT at INN: code | pass | 231, want 231 |
| NEWGROUPS 700101 000000 GMT at INN: line format | pass | local.admin 0 1 y |
| NEWGROUPS 700101 000000 GMT at INN: line format | pass | local.blocked 153 1 y |
| NEWGROUPS 700101 000000 GMT at INN: line format | pass | local.one 2037 1 y |
| NEWGROUPS 700101 000000 GMT at INN: line format | pass | local.test 190 1 y |
| NEWGROUPS 700101 000000 GMT at INN: line format | pass | local.two 263 1 y |
| NEWGROUPS 700101 000000 GMT at INN: line format | pass | local.moderated 72 1 m |
| NEWGROUPS 700101 000000 GMT: shared groups listed alike | pass | gonn ["local.blocked" "local.one" "local.two"], INN ["local.blocked" "local.one" "local.two"] |
| NEWGROUPS 19700101 000000 at gonn: code | pass | 231, want 231 |
| NEWGROUPS 19700101 000000 at gonn: line format | pass | local.admin 0 1 y |
| NEWGROUPS 19700101 000000 at gonn: line format | pass | local.blocked 8 1 y |
| NEWGROUPS 19700101 000000 at gonn: line format | pass | local.moderated 4 1 m |
| NEWGROUPS 19700101 000000 at gonn: line format | pass | local.one 114 1 y |
| NEWGROUPS 19700101 000000 at gonn: line format | pass | local.test 10 1 y |
| NEWGROUPS 19700101 000000 at gonn: line format | pass | local.two 14 1 y |
| NEWGROUPS 19700101 000000 at INN: code | pass | 231, want 231 |
| NEWGROUPS 19700101 000000 at INN: line format | pass | local.admin 0 1 y |
| NEWGROUPS 19700101 000000 at INN: line format | pass | local.blocked 153 1 y |
| NEWGROUPS 19700101 000000 at INN: line format | pass | local.one 2037 1 y |
| NEWGROUPS 19700101 000000 at INN: line format | pass | local.test 190 1 y |
| NEWGROUPS 19700101 000000 at INN: line format | pass | local.two 263 1 y |
| NEWGROUPS 19700101 000000 at INN: line format | pass | local.moderated 72 1 m |
| NEWGROUPS 19700101 000000: shared groups listed alike | pass | gonn ["local.blocked" "local.one" "local.two"], INN ["local.blocked" "local.one" "local.two"] |
| NEWGROUPS 20991231 235959 GMT at gonn: code | pass | 231, want 231 |
| NEWGROUPS 20991231 235959 GMT at INN: code | pass | 231, want 231 |
| NEWGROUPS 20991231 235959 GMT: shared groups listed alike | pass | gonn [], INN [] |
| NEWGROUPS 2026 at gonn: code | pass | 501, want 501 |
| NEWGROUPS 2026 at INN: code | pass | 501, want 501 |
| NEWGROUPS 2026: shared groups listed alike | pass | gonn [], INN [] |
| NEWGROUPS 20261301 000000 GMT at gonn: code | pass | 501, want 501 |
| NEWGROUPS 20261301 000000 GMT at INN: code | pass | 501, want 501 |
| NEWGROUPS 20261301 000000 GMT: shared groups listed alike | pass | gonn [], INN [] |
| NEWGROUPS 20261201 000000 UTC at gonn: code | pass | 501, want 501 |
| NEWGROUPS 20261201 000000 UTC at INN: code | pass | 501, want 501 |
| NEWGROUPS 20261201 000000 UTC: shared groups listed alike | pass | gonn [], INN [] |
| LIST ACTIVE.TIMES at gonn: code | pass | 215, want 215 |
| LIST ACTIVE.TIMES at gonn: line format | pass | local.admin 1797287786 gonn |
| LIST ACTIVE.TIMES at gonn: line format | pass | local.blocked 1797287786 gonn |
| LIST ACTIVE.TIMES at gonn: line format | pass | local.moderated 1797287786 gonn |
| LIST ACTIVE.TIMES at gonn: line format | pass | local.one 1797287786 gonn |
| LIST ACTIVE.TIMES at gonn: line format | pass | local.test 1797287786 gonn |
| LIST ACTIVE.TIMES at gonn: line format | pass | local.two 1797287786 gonn |
| LIST ACTIVE.TIMES at INN: code | pass | 215, want 215 |
| LIST ACTIVE.TIMES at INN: line format | pass | local.admin 1797278976 kris@server.local |
| LIST ACTIVE.TIMES at INN: line format | pass | local.blocked 1797278976 kris@server.local |
| LIST ACTIVE.TIMES at INN: line format | pass | local.one 1797278976 kris@server.local |
| LIST ACTIVE.TIMES at INN: line format | pass | local.test 1797278976 kris@server.local |
| LIST ACTIVE.TIMES at INN: line format | pass | local.two 1797278976 kris@server.local |
| LIST ACTIVE.TIMES at INN: line format | pass | local.moderated 1797278976 kris@server.local |
| LIST ACTIVE.TIMES: shared groups listed alike | pass | gonn ["local.blocked" "local.one" "local.two"], INN ["local.blocked" "local.one" "local.two"] |
| LIST ACTIVE.TIMES local.* at gonn: code | pass | 215, want 215 |
| LIST ACTIVE.TIMES local.* at gonn: line format | pass | local.admin 1797287786 gonn |
| LIST ACTIVE.TIMES local.* at gonn: line format | pass | local.blocked 1797287786 gonn |
| LIST ACTIVE.TIMES local.* at gonn: line format | pass | local.moderated 1797287786 gonn |
| LIST ACTIVE.TIMES local.* at gonn: line format | pass | local.one 1797287786 gonn |
| LIST ACTIVE.TIMES local.* at gonn: line format | pass | local.test 1797287786 gonn |
| LIST ACTIVE.TIMES local.* at gonn: line format | pass | local.two 1797287786 gonn |
| LIST ACTIVE.TIMES local.* at INN: code | pass | 215, want 215 |
| LIST ACTIVE.TIMES local.* at INN: line format | pass | local.admin 1797278976 kris@server.local |
| LIST ACTIVE.TIMES local.* at INN: line format | pass | local.blocked 1797278976 kris@server.local |
| LIST ACTIVE.TIMES local.* at INN: line format | pass | local.one 1797278976 kris@server.local |
| LIST ACTIVE.TIMES local.* at INN: line format | pass | local.test 1797278976 kris@server.local |
| LIST ACTIVE.TIMES local.* at INN: line format | pass | local.two 1797278976 kris@server.local |
| LIST ACTIVE.TIMES local.* at INN: line format | pass | local.moderated 1797278976 kris@server.local |
| LIST ACTIVE.TIMES local.*: shared groups listed alike | pass | gonn ["local.blocked" "local.one" "local.two"], INN ["local.blocked" "local.one" "local.two"] |
| LIST ACTIVE.TIMES nothing.* at INN: code | pass | 215, want 215 |
| LIST ACTIVE.TIMES nothing.* at gonn: code | pass | 215, want 215 |
| LIST ACTIVE.TIMES nothing.*: shared groups listed alike | pass | gonn [], INN [] |
| path: an article from INN is served at gonn with gonn!!INN in front | pass | Path: gonn-conformance.test!!server.home.koehntopp.de!.POSTED.kk-monitor.home.koehntopp.de!not-for-mail; want a prefix gonn-conformance.test!!server.home.koehntopp.de! (RFC 5537 section 3.2.1) |
| path: an article from gonn reaches INN with gonn's identity once, after INN's | pass | Path: server.home.koehntopp.de!gonn-conformance.test!.MISMATCH.harness!not-for-mail (RFC 5537 section 3.2.1) |
| hdr: POST to INN | pass | 240 Article received <hdr.37a1f07e91@conformance.test> |
| hdr: INN relays to gonn | pass | 223 0 <hdr.37a1f07e91@conformance.test> Article exists |
| hdr: HDR Subject <hdr.37a1f07e91@conformance.test> | pass | gonn 225 ["0 conformance hdr"], INN 225 ["0 conformance hdr"] |
| hdr: XHDR Subject <hdr.37a1f07e91@conformance.test> | pass | gonn 221 ["<hdr.37a1f07e91@conformance.test> conformance hdr"], INN 221 ["<hdr.37a1f07e91@conformance.test> conformance hdr"] |
| hdr: HDR subject <hdr.37a1f07e91@conformance.test> | pass | gonn 225 ["0 conformance hdr"], INN 225 ["0 conformance hdr"] |
| hdr: XHDR subject <hdr.37a1f07e91@conformance.test> | pass | gonn 221 ["<hdr.37a1f07e91@conformance.test> conformance hdr"], INN 221 ["<hdr.37a1f07e91@conformance.test> conformance hdr"] |
| hdr: HDR Message-ID <hdr.37a1f07e91@conformance.test> | pass | gonn 225 ["0 <hdr.37a1f07e91@conformance.test>"], INN 225 ["0 <hdr.37a1f07e91@conformance.test>"] |
| hdr: XHDR Message-ID <hdr.37a1f07e91@conformance.test> | pass | gonn 221 ["<hdr.37a1f07e91@conformance.test> <hdr.37a1f07e91@conformance.test>"], INN 221 ["<hdr.37a1f07e91@conformance.test> <hdr.37a1f07e91@conformance.test>"] |
| hdr: HDR X-Repeat <hdr.37a1f07e91@conformance.test> | pass | gonn 225 ["0 first"], INN 225 ["0 first"] |
| hdr: XHDR X-Repeat <hdr.37a1f07e91@conformance.test> | pass | gonn 221 ["<hdr.37a1f07e91@conformance.test> first"], INN 221 ["<hdr.37a1f07e91@conformance.test> first"] |
| hdr: HDR x-folded <hdr.37a1f07e91@conformance.test> | pass | gonn 225 ["0 one two"], INN 225 ["0 one two"] |
| hdr: XHDR x-folded <hdr.37a1f07e91@conformance.test> | pass | gonn 221 ["<hdr.37a1f07e91@conformance.test> one two"], INN 221 ["<hdr.37a1f07e91@conformance.test> one two"] |
| hdr: HDR X-Tab <hdr.37a1f07e91@conformance.test> | pass | gonn 225 ["0 a b"], INN 225 ["0 a b"] |
| hdr: XHDR X-Tab <hdr.37a1f07e91@conformance.test> | pass | gonn 221 ["<hdr.37a1f07e91@conformance.test> a b"], INN 221 ["<hdr.37a1f07e91@conformance.test> a b"] |
| hdr: HDR Organization <hdr.37a1f07e91@conformance.test> | pass | gonn 225 ["0 Conformance"], INN 225 ["0 Conformance"] |
| hdr: XHDR Organization <hdr.37a1f07e91@conformance.test> | pass | gonn 221 ["<hdr.37a1f07e91@conformance.test> Conformance"], INN 221 ["<hdr.37a1f07e91@conformance.test> Conformance"] |
| hdr: HDR X-Missing <hdr.37a1f07e91@conformance.test> | pass | gonn 225 ["0 "], INN 225 ["0 "] |
| hdr: XHDR X-Missing <hdr.37a1f07e91@conformance.test> | pass | gonn 221 [], INN 221 [] |
| hdr: HDR :lines <id> (differs: INN has metadata only from its overview) | pass | gonn 225 ["0 2"], INN 503 [] |
| hdr: XHDR :lines <id> (differs: INN has metadata only from its overview) | pass | gonn 221 ["<hdr.37a1f07e91@conformance.test> 2"], INN 221 [] |
| hdr: HDR :bytes <id> (differs: INN has metadata only from its overview) | pass | gonn 225 ["0 627"], INN 503 [] |
| hdr: XHDR :bytes <id> (differs: INN has metadata only from its overview) | pass | gonn 221 ["<hdr.37a1f07e91@conformance.test> 627"], INN 221 [] |
| hdr: HDR Subject <hdr-unknown.37a1f07e91@conformance.test> | pass | gonn 430 [], INN 430 [] |
| hdr: XHDR Subject <hdr-unknown.37a1f07e91@conformance.test> | pass | gonn 430 [], INN 430 [] |
| hdr: HDR Subject 1- | pass | gonn 412 [], INN 412 [] |
| hdr: HDR Subject | pass | gonn 412 [], INN 412 [] |
| hdr: XHDR Subject 1- | pass | gonn 412 [], INN 412 [] |
| hdr: XHDR Subject | pass | gonn 412 [], INN 412 [] |
| hdr: HDR | pass | gonn 501 [], INN 501 [] |
| hdr: XHDR | pass | gonn 501 [], INN 501 [] |
| hdr: LIST HEADERS RANGE | pass | gonn 215 [":" ":bytes" ":lines"], INN 215 [":" ":bytes" ":lines"] |
| hdr: LIST HEADERS (differs: INN has metadata only from its overview) | pass | gonn 215 [":" ":bytes" ":lines"], INN 215 [":"] |
| hdr: LIST HEADERS MSGID (differs: INN has metadata only from its overview) | pass | gonn 215 [":" ":bytes" ":lines"], INN 215 [":"] |
| hdr: HDR Subject n | pass | gonn 225 ["conformance hdr"], INN 225 ["conformance hdr"] |
| hdr: HDR Subject n-n | pass | gonn 225 ["conformance hdr"], INN 225 ["conformance hdr"] |
| hdr: XHDR Subject n | pass | gonn 221 ["conformance hdr"], INN 221 ["conformance hdr"] |
| hdr: XHDR Subject n-n | pass | gonn 221 ["conformance hdr"], INN 221 ["conformance hdr"] |
| hdr: HDR subject n | pass | gonn 225 ["conformance hdr"], INN 225 ["conformance hdr"] |
| hdr: HDR subject n-n | pass | gonn 225 ["conformance hdr"], INN 225 ["conformance hdr"] |
| hdr: XHDR subject n | pass | gonn 221 ["conformance hdr"], INN 221 ["conformance hdr"] |
| hdr: XHDR subject n-n | pass | gonn 221 ["conformance hdr"], INN 221 ["conformance hdr"] |
| hdr: HDR Message-ID n | pass | gonn 225 ["<hdr.37a1f07e91@conformance.test>"], INN 225 ["<hdr.37a1f07e91@conformance.test>"] |
| hdr: HDR Message-ID n-n | pass | gonn 225 ["<hdr.37a1f07e91@conformance.test>"], INN 225 ["<hdr.37a1f07e91@conformance.test>"] |
| hdr: XHDR Message-ID n | pass | gonn 221 ["<hdr.37a1f07e91@conformance.test>"], INN 221 ["<hdr.37a1f07e91@conformance.test>"] |
| hdr: XHDR Message-ID n-n | pass | gonn 221 ["<hdr.37a1f07e91@conformance.test>"], INN 221 ["<hdr.37a1f07e91@conformance.test>"] |
| hdr: HDR X-Repeat n | pass | gonn 225 ["first"], INN 225 ["first"] |
| hdr: HDR X-Repeat n-n | pass | gonn 225 ["first"], INN 225 ["first"] |
| hdr: XHDR X-Repeat n | pass | gonn 221 ["first"], INN 221 ["first"] |
| hdr: XHDR X-Repeat n-n | pass | gonn 221 ["first"], INN 221 ["first"] |
| hdr: HDR x-folded n | pass | gonn 225 ["one two"], INN 225 ["one two"] |
| hdr: HDR x-folded n-n | pass | gonn 225 ["one two"], INN 225 ["one two"] |
| hdr: XHDR x-folded n | pass | gonn 221 ["one two"], INN 221 ["one two"] |
| hdr: XHDR x-folded n-n | pass | gonn 221 ["one two"], INN 221 ["one two"] |
| hdr: HDR X-Tab n | pass | gonn 225 ["a b"], INN 225 ["a b"] |
| hdr: HDR X-Tab n-n | pass | gonn 225 ["a b"], INN 225 ["a b"] |
| hdr: XHDR X-Tab n | pass | gonn 221 ["a b"], INN 221 ["a b"] |
| hdr: XHDR X-Tab n-n | pass | gonn 221 ["a b"], INN 221 ["a b"] |
| hdr: HDR Organization n | pass | gonn 225 ["Conformance"], INN 225 ["Conformance"] |
| hdr: HDR Organization n-n | pass | gonn 225 ["Conformance"], INN 225 ["Conformance"] |
| hdr: XHDR Organization n | pass | gonn 221 ["Conformance"], INN 221 ["Conformance"] |
| hdr: XHDR Organization n-n | pass | gonn 221 ["Conformance"], INN 221 ["Conformance"] |
| hdr: HDR X-Missing n | pass | gonn 225 [""], INN 225 [""] |
| hdr: HDR X-Missing n-n | pass | gonn 225 [""], INN 225 [""] |
| hdr: XHDR X-Missing n | pass | gonn 221 [], INN 221 [] |
| hdr: XHDR X-Missing n-n | pass | gonn 221 [], INN 221 [] |
| hdr: HDR :lines n | pass | gonn 225 ["2"], INN 225 ["2"] |
| hdr: HDR :lines n-n | pass | gonn 225 ["2"], INN 225 ["2"] |
| hdr: XHDR :lines n | pass | gonn 221 ["2"], INN 221 ["2"] |
| hdr: XHDR :lines n-n | pass | gonn 221 ["2"], INN 221 ["2"] |
| hdr: HDR X-Repeat (current article) | pass | gonn 225 ["first"], INN 225 ["first"] |
| hdr: XHDR X-Repeat (current article) | pass | gonn 221 ["first"], INN 221 ["first"] |
| hdr: HDR Subject 5-3 | pass | gonn 423 [], INN 423 [] |
| hdr: XHDR Subject 5-3 (differs: RFC 2980 section 2.6 answers 420) | pass | gonn 420 [], INN 221 [] |
| hdr: HDR Subject 999999999 | pass | gonn 423 [], INN 423 [] |
| hdr: XHDR Subject 999999999 (differs: RFC 2980 section 2.6 answers 420) | pass | gonn 420 [], INN 221 [] |
| hdr: HDR Subject 999999999- | pass | gonn 423 [], INN 423 [] |
| hdr: XHDR Subject 999999999- (differs: RFC 2980 section 2.6 answers 420) | pass | gonn 420 [], INN 221 [] |
| reader: POST shared article 1 to INN | pass | 240 Article received <reader-1.37a1f07e91@conformance.test> |
| reader: shared article 1 relayed to gonn | pass | 223 0 <reader-1.37a1f07e91@conformance.test> Article exists |
| reader: POST shared article 2 to INN | pass | 240 Article received <reader-2.37a1f07e91@conformance.test> |
| reader: shared article 2 relayed to gonn | pass | 223 0 <reader-2.37a1f07e91@conformance.test> Article exists |
| reader: POST shared article 3 to INN | pass | 240 Article received <reader-3.37a1f07e91@conformance.test> |
| reader: shared article 3 relayed to gonn | pass | 223 0 <reader-3.37a1f07e91@conformance.test> Article exists |
| reader: greeting | DIFF | INN 200, gonn 201 |
| reader 001: CAPABILITIES | DIFF | INN 101, 8 lines; gonn 101, 7 lines; -INN +gonn: -COMPRESS DEFLATE; -LIST ACTIVE ACTIVE.TIMES COUNTS DISTRIB.PATS DISTRIBUTIONS HEADERS MODERATORS MOTD NEWSGROUPS OVERVIEW.FMT SUBSCRIPTIONS; +LIST ACTIVE ACTIVE.TIMES COUNTS HEADERS MODERATORS MOTD NEWSGROUPS OVERVIEW.FMT; +NEWNEWS; -XPAT |
| reader 002: MODE READER | same | 200 |
| reader 003: HELP | DIFF | INN 100, 27 lines; gonn 100, 21 lines; -INN +gonn: -AUTHINFO; -COMPRESS; -IHAVE; -STARTTLS; -XGTITLE; -XPAT |
| reader 004: DATE | same | 111 yyyymmddhhmmss |
| reader 005: LIST | same | 215, 6 lines |
| reader 006: LIST ACTIVE | same | 215, 6 lines |
| reader 007: LIST ACTIVE local.t* | same | 215, 2 lines |
| reader 008: LIST ACTIVE.TIMES | same | 215, 6 lines |
| reader 009: LIST NEWSGROUPS | DIFF | INN 215, 6 lines; gonn 215, 6 lines; -INN +gonn: -local.moderated	Moderated conformance test group (Moderated).; +local.moderated	Moderated conformance test group (Moderated) |
| reader 010: LIST NEWSGROUPS local.one | same | 215, 1 line |
| reader 011: LIST OVERVIEW.FMT | DIFF | INN 215, 8 lines; gonn 215, 7 lines; -INN +gonn: -Xref:full |
| reader 012: LIST HEADERS | DIFF | INN 215, 1 line; gonn 215, 3 lines; -INN +gonn: +:bytes; +:lines |
| reader 013: LIST HEADERS MSGID | DIFF | INN 215, 1 line; gonn 215, 3 lines; -INN +gonn: +:bytes; +:lines |
| reader 014: LIST HEADERS RANGE | same | 215, 3 lines |
| reader 015: LIST COUNTS | same | 215, 6 lines |
| reader 016: LIST DISTRIB.PATS | DIFF | INN 215, gonn 501 |
| reader 017: LIST DISTRIBUTIONS | DIFF | INN 215, gonn 501 |
| reader 018: LIST MODERATORS | same | 215, 9 lines |
| reader 019: LIST SUBSCRIPTIONS | DIFF | INN 215, gonn 501 |
| reader 020: LIST MOTD | same | 503 |
| reader 021: LIST NOSUCHKEYWORD | same | 501 |
| reader 022: LIST ACTIVE local.* extra | same | 501 |
| reader 023: NEWGROUPS 20200101 000000 GMT | same | 231, 6 lines |
| reader 024: NEWGROUPS 200101 000000 GMT | same | 231, 6 lines |
| reader 025: NEWGROUPS 20991231 000000 GMT | same | 231 |
| reader 026: NEWGROUPS 2020 000000 | same | 501 |
| reader 027: ARTICLE | same | 412 |
| reader 028: HEAD 1 | same | 412 |
| reader 029: BODY | same | 412 |
| reader 030: STAT | same | 412 |
| reader 031: NEXT | same | 412 |
| reader 032: LAST | same | 412 |
| reader 033: LISTGROUP | same | 412 |
| reader 034: OVER | same | 412 |
| reader 035: XOVER 1-2 | same | 412 |
| reader 036: HDR Subject 1-2 | same | 412 |
| reader 037: XHDR Subject 1-2 | same | 412 |
| reader 038: ARTICLE {missing} | same | 430 |
| reader 039: HEAD {missing} | same | 430 |
| reader 040: BODY {missing} | same | 430 |
| reader 041: STAT {missing} | same | 430 |
| reader 042: OVER {missing} | same | 503 |
| reader 043: HDR Subject {missing} | same | 430 |
| reader 044: XHDR Subject {missing} | same | 430 |
| reader 045: GROUP local.nosuchgroup | same | 411 |
| reader 046: LISTGROUP local.nosuchgroup | same | 411 |
| reader 047: GROUP | same | 501 |
| reader 048: GROUP local.admin | same | 211 0 N 0 local.admin |
| reader 049: STAT | same | 420 |
| reader 050: ARTICLE | same | 420 |
| reader 051: NEXT | same | 420 |
| reader 052: LAST | same | 420 |
| reader 053: OVER | same | 420 |
| reader 054: HDR Subject | same | 420 |
| reader 055: GROUP local.test | same | 211 N N #3 local.test |
| reader 056: LISTGROUP | DIFF | INN 211 N N #3 local.test, 192 lines; gonn 211 N N #3 local.test, 13 lines; -INN +gonn: -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; -N; ... |
| reader 057: LISTGROUP local.test {n1}-{n3} | same | 211 N N #3 local.test, 3 lines |
| reader 058: LISTGROUP local.test {n2}- | same | 211 N N #3 local.test, 2 lines |
| reader 059: LISTGROUP local.test {n3}-{n1} | same | 211 N N #3 local.test |
| reader 060: LISTGROUP local.test {n1} | same | 211 N N #3 local.test, 1 line |
| reader 061: LISTGROUP local.test x-y | same | 501 |
| reader 062: STAT {n1} | same | 223 #1 <reader-1.37a1f07e91@conformance.test> |
| reader 063: ARTICLE | same | 220 #1 <reader-1.37a1f07e91@conformance.test>, 10 lines |
| reader 064: ARTICLE {n1} | same | 220 #1 <reader-1.37a1f07e91@conformance.test>, 10 lines |
| reader 065: HEAD {n2} | same | 221 #2 <reader-2.37a1f07e91@conformance.test>, 9 lines |
| reader 066: BODY {n2} | same | 222 #2 <reader-2.37a1f07e91@conformance.test>, 3 lines |
| reader 067: ARTICLE {n3} | same | 220 #3 <reader-3.37a1f07e91@conformance.test>, 11 lines |
| reader 068: STAT {n2} | same | 223 #2 <reader-2.37a1f07e91@conformance.test> |
| reader 069: NEXT | same | 223 #3 <reader-3.37a1f07e91@conformance.test> |
| reader 070: LAST | same | 223 #2 <reader-2.37a1f07e91@conformance.test> |
| reader 071: LAST | same | 223 #1 <reader-1.37a1f07e91@conformance.test> |
| reader 072: STAT | same | 223 #1 <reader-1.37a1f07e91@conformance.test> |
| reader 073: ARTICLE {id2} | same | 220 0 <reader-2.37a1f07e91@conformance.test>, 13 lines |
| reader 074: HEAD {id3} | same | 221 0 <reader-3.37a1f07e91@conformance.test>, 9 lines |
| reader 075: BODY {id1} | same | 222 0 <reader-1.37a1f07e91@conformance.test>, 1 line |
| reader 076: STAT {id3} | same | 223 0 <reader-3.37a1f07e91@conformance.test> |
| reader 077: STAT | same | 223 #1 <reader-1.37a1f07e91@conformance.test> |
| reader 078: ARTICLE 999999999 | same | 423 |
| reader 079: STAT 999999999 | same | 423 |
| reader 080: ARTICLE abc | same | 501 |
| reader 081: STAT <no-angle-close | same | 501 |
| reader 082: OVER {n1}-{n3} | same | 224, 3 lines |
| reader 083: XOVER {n1}-{n3} | same | 224, 3 lines |
| reader 084: OVER {n2} | same | 224, 1 line |
| reader 085: OVER {id2} | same | 503 |
| reader 086: OVER | same | 224, 1 line |
| reader 087: OVER {n3}-{n1} | same | 423 |
| reader 088: OVER 999999999- | same | 423 |
| reader 089: XOVER 999999999 | DIFF | INN 224, gonn 420 |
| reader 090: OVER abc | same | 501 |
| reader 091: HDR Subject {n1}-{n3} | same | 225, 3 lines |
| reader 092: HDR subject {n1}- | same | 225, 3 lines |
| reader 093: HDR Message-ID {id1} | same | 225, 1 line |
| reader 094: HDR References {n2} | same | 225, 1 line |
| reader 095: HDR Keywords {n1}-{n3} | same | 225, 3 lines |
| reader 096: HDR :bytes {n1} | same | 225, 1 line |
| reader 097: HDR :lines {n1}-{n3} | same | 225, 3 lines |
| reader 098: HDR Path {n1} | same | 225, 1 line |
| reader 099: HDR Subject | same | 225, 1 line |
| reader 100: HDR Subject {n3}-{n1} | same | 423 |
| reader 101: HDR Subject 999999999 | same | 423 |
| reader 102: XHDR Subject {n1}-{n3} | same | 221, 3 lines |
| reader 103: XHDR Subject {id2} | same | 221, 1 line |
| reader 104: XHDR Subject | same | 221, 1 line |
| reader 105: XHDR Subject 999999999 | DIFF | INN 221, gonn 420 |
| reader 106: STAT {high} | same | 223 #3 <reader-3.37a1f07e91@conformance.test> |
| reader 107: NEXT | same | 421 |
| reader 108: STAT | same | 223 #3 <reader-3.37a1f07e91@conformance.test> |
| reader 109: STAT {low} | DIFF | INN 223 N <reader-1.99011c8dbe@conformance.test>, gonn 223 N <reader-1.fc360c9f7f@conformance.test> |
| reader 110: LAST | same | 422 |
| reader 111: STAT | DIFF | INN 223 N <reader-1.99011c8dbe@conformance.test>, gonn 223 N <reader-1.fc360c9f7f@conformance.test> |
| reader 112: NOSUCHCOMMAND | same | 500 |
| reader 113: DATE extra | same | 501 |
| reader 114: MODE NOSUCHMODE | same | 501 |
| reader 115: CAPABILITIES NOSUCHKEYWORD | DIFF | INN 101, 8 lines; gonn 101, 7 lines; -INN +gonn: -COMPRESS DEFLATE; -LIST ACTIVE ACTIVE.TIMES COUNTS DISTRIB.PATS DISTRIBUTIONS HEADERS MODERATORS MOTD NEWSGROUPS OVERVIEW.FMT SUBSCRIPTIONS; +LIST ACTIVE ACTIVE.TIMES COUNTS HEADERS MODERATORS MOTD NEWSGROUPS OVERVIEW.FMT; +NEWNEWS; -XPAT |
| reader 116: POST (new article) | same | 340 240 |
| reader 117: POST (duplicate Message-ID) | same | 340 441 |
| reader 118: POST (no Newsgroups) | same | 340 441 |
| reader 119: POST (unknown group) | same | 340 441 |
| reader 120: POST (bad Message-ID) | same | 340 441 |
| reader 121: POST (moderated group, no Approved) | same | 340 240 |
| smoke: TAKETHIS to gonn, local.blocked | pass | 239 <smoke-blk-g.37a1f07e91@conformance.test> |
| smoke: TAKETHIS to gonn, local.one after local.blocked | pass | 239 <smoke-blk-g-marker.37a1f07e91@conformance.test> |
| smoke: POST to INN, local.blocked | pass | 240 Article received <smoke-blk-i.37a1f07e91@conformance.test> |
| smoke: POST to INN, local.one after local.blocked | pass | 240 Article received <smoke-blk-i-marker.37a1f07e91@conformance.test> |
| smoke: gonn relays the local.one article that follows | pass | 223 0 <smoke-blk-g-marker.37a1f07e91@conformance.test> status |
| smoke: INN relays the local.one article that follows | pass | 223 0 <smoke-blk-i-marker.37a1f07e91@conformance.test> Article exists |
| smoke: gonn does not relay local.blocked, STAT at INN | pass | 430 No such article |
| smoke: gonn's local.blocked article not in INN's history | pass | <smoke-blk-g.37a1f07e91@conformance.test> found: false |
| smoke: INN does not relay local.blocked, STAT at gonn | pass | 430 No article with that Message-ID |
| smoke: TAKETHIS to gonn, local.one | pass | 239 <smoke-g2i.37a1f07e91@conformance.test> |
| smoke: gonn relays to INN, STAT at INN | pass | 223 0 <smoke-g2i.37a1f07e91@conformance.test> status |
| smoke: gonn's article in INN's history | pass | <smoke-g2i.37a1f07e91@conformance.test> |
| smoke: POST to INN, local.two | pass | 240 Article received <smoke-i2g.37a1f07e91@conformance.test> |
| smoke: INN's post in INN's history | pass | <smoke-i2g.37a1f07e91@conformance.test> |
| smoke: INN relays to gonn, STAT at gonn | pass | 223 0 <smoke-i2g.37a1f07e91@conformance.test> Article exists |
| smoke: TAKETHIS to gonn, first offer | pass | 239 <smoke-reoffer.37a1f07e91@conformance.test> |
| smoke: TAKETHIS to gonn, second offer | pass | 439 <smoke-reoffer.37a1f07e91@conformance.test> |
| smoke: CHECK of an article gonn has | pass | 438 <smoke-reoffer.37a1f07e91@conformance.test> |
| gonn → INN: body-long-line | same | A body line of 2000 octets (RFC 5537 section 2). gonn 239 <body-long-line-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @03004F4E4500000000000000053E00000001@; STAT 223 0 <body-long-line-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: control-cancel | same | A cancel control message for an article neither site has (RFC 5537 section 5.3). gonn 239 <control-cancel-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @030054574F00000000000000057200000001@; STAT 502 Read access denied for this article). |
| gonn → INN: date-future-1h | same | Date one hour in the future (MAY be rejected) (RFC 5537 section 3.6 step 2). gonn 239 <date-future-1h-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @030054574F00000000000000057D00000001@; STAT 223 0 <date-future-1h-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: date-future-48h | same | Date 48 hours in the future (MUST be rejected) (RFC 5537 section 3.6 step 2). gonn 439 <date-future-48h-g2i.37a1f07e91@conformance.test>; INN refused it too (439 <date-future-48h-i2g.37a1f07e91@conformance.test>). |
| gonn → INN: date-gmt | same | Date with the zone GMT (RFC 5536 section 3.1.1 and Appendix B). gonn 239 <date-gmt-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @03004F4E4500000000000000054900000001@; STAT 223 0 <date-gmt-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: date-missing | same | No Date and no Injection-Date (MUST be rejected) (RFC 5537 section 3.6 step 1). gonn 439 <date-missing-g2i.37a1f07e91@conformance.test>; INN refused it too (439 <date-missing-i2g.37a1f07e91@conformance.test>). |
| gonn → INN: date-numeric-zone | same | Date with a numeric zone, +0100 (RFC 5536 section 3.1.1). gonn 239 <date-numeric-zone-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @030054574F00000000000000057C00000001@; STAT 223 0 <date-numeric-zone-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: date-obsolete-zone | same | Date with the obsolete zone EST (RFC 5536 section 3.1.1 (obs-zone, RFC 5322 section 4.3)). gonn 239 <date-obsolete-zone-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @03004F4E4500000000000000054800000001@; STAT 223 0 <date-obsolete-zone-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: date-old-100d | same | Date 100 days old, outside a 90-day cutoff interval (RFC 5537 sections 3.3 and 3.6 step 3). gonn 439 <date-old-100d-g2i.37a1f07e91@conformance.test>; INN refused it too (439 <date-old-100d-i2g.37a1f07e91@conformance.test>). |
| gonn → INN: header-8bit | same | Raw UTF-8 in Subject and From (RFC 5536 section 2.2 (header fields are US-ASCII)). gonn 239 <header-8bit-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @030054574F00000000000000057B00000001@; STAT 223 0 <header-8bit-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: header-duplicate-newsgroups | same | Two Newsgroups header fields, naming different groups (RFC 5536 section 3 (at most once)). gonn 439 <header-duplicate-newsgroups-g2i.37a1f07e91@conformance.test>; INN refused it too (439 <header-duplicate-newsgroups-i2g.37a1f07e91@conformance.test>). |
| gonn → INN: header-duplicate-subject | same | Two Subject header fields (RFC 5536 section 3.1 (exactly one of each)). gonn 439 <header-duplicate-subject-g2i.37a1f07e91@conformance.test>; INN refused it too (439 <header-duplicate-subject-i2g.37a1f07e91@conformance.test>). |
| gonn → INN: header-folded | same | Folded Subject and References, with spaces and tabs (RFC 5536 section 2.2). gonn 239 <header-folded-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @03004F4E4500000000000000054700000001@; STAT 223 0 <header-folded-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: header-long-line | same | A header field line of 1200 octets (RFC 5536 section 2.2 (MAY accept more than 998)). gonn 239 <header-long-line-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @030054574F00000000000000057A00000001@; STAT 223 0 <header-long-line-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: message-id-no-at | same | A Message-ID without @ (RFC 5536 section 3.1.3). gonn 439 <message-id-no-at-g2i.37a1f07e91>; INN refused it too (439 <message-id-no-at-i2g.37a1f07e91>). |
| gonn → INN: moderated-approved | same | Posted to a moderated group with Approved (RFC 5536 section 3.2.1). gonn 239 <moderated-approved-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @03004F4E4500000000000000054600000001@; STAT 223 0 <moderated-approved-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: moderated-unapproved | same | Posted to a moderated group without Approved (a serving agent must reject it) (RFC 5537 section 3.7 step 5). gonn 439 <moderated-unapproved-g2i.37a1f07e91@conformance.test>; INN refused it too (439 <moderated-unapproved-i2g.37a1f07e91@conformance.test>). |
| gonn → INN: newsgroups-folded | same | Newsgroups folded after a comma (MUST be accepted) (RFC 5536 section 3.1.4). gonn 239 <newsgroups-folded-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @030054574F00000000000000057900000001@; STAT 223 0 <newsgroups-folded-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: newsgroups-long | same | A Newsgroups line of about 1300 octets, 80 groups (RFC 5536 sections 2.2 and 3.1.4). gonn 239 <newsgroups-long-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @03004F4E4500000000000000054500000001@; STAT 223 0 <newsgroups-long-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: newsgroups-missing | same | No Newsgroups header field (MUST be rejected) (RFC 5537 section 3.6 step 1). gonn 439 <newsgroups-missing-g2i.37a1f07e91@conformance.test>; INN refused it too (439 <newsgroups-missing-i2g.37a1f07e91@conformance.test>). |
| gonn → INN: newsgroups-uncarried | same | Crossposted to a carried and an uncarried group (RFC 5537 section 3.6). gonn 239 <newsgroups-uncarried-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @030054574F00000000000000057800000001@; STAT 223 0 <newsgroups-uncarried-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: path-diagnostic-match | same | A !! diagnostic in Path (RFC 5537 section 3.2.1). gonn 239 <path-diagnostic-match-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @03004F4E4500000000000000054400000001@; STAT 223 0 <path-diagnostic-match-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: path-diagnostic-mismatch | same | A .MISMATCH. diagnostic in Path (RFC 5537 section 3.2.1). gonn 239 <path-diagnostic-mismatch-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @030054574F00000000000000057700000001@; STAT 223 0 <path-diagnostic-mismatch-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: path-diagnostic-posted | same | A .POSTED diagnostic in Path (RFC 5537 section 3.2.1). gonn 239 <path-diagnostic-posted-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @03004F4E4500000000000000054300000001@; STAT 223 0 <path-diagnostic-posted-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: path-missing | same | No Path header field (RFC 5536 section 3.1.5 and RFC 5537 section 3.6 step 4). gonn 439 <path-missing-g2i.37a1f07e91@conformance.test>; INN refused it too (439 <path-missing-i2g.37a1f07e91@conformance.test>). |
| gonn → INN: path-own-identity-posted | same | The receiving site's identity after a POSTED diagnostic (RFC 5537 sections 3.2.1 and 3.6). gonn 239 <path-own-identity-posted-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @030054574F00000000000000057600000001@; STAT 223 0 <path-own-identity-posted-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: path-own-identity | DIFF | The receiving site's own identity in Path (RFC 5537 sections 3.3 and 3.6). gonn 439 <path-own-identity-g2i.37a1f07e91@conformance.test>; INN accepted it (239 <path-own-identity-i2g.37a1f07e91@conformance.test>), and gonn stored INN's relayed copy (STAT 223 0 <path-own-identity-i2g.37a1f07e91@conformance.test> Article exists). |
| gonn → INN: path-tail-with-dots | same | A tail entry with dots (tail-entry is path-nodot) (RFC 5536 section 3.1.5). gonn 439 <path-tail-with-dots-g2i.37a1f07e91@conformance.test>; INN accepted it (239 <path-tail-with-dots-i2g.37a1f07e91@conformance.test>): the difference is in the INN → gonn row. |
| gonn → INN: supersedes | same | Supersedes for an article neither site has (RFC 5537 section 5.4 and RFC 5536 section 3.2.12). gonn 239 <supersedes-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @03004F4E4500000000000000054200000001@; STAT 223 0 <supersedes-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: valid-crosspost | same | Crossposted to two carried groups (RFC 5536 section 3.1.4). gonn 239 <valid-crosspost-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @030054574F00000000000000057500000001@; STAT 223 0 <valid-crosspost-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: valid-dot-lines | same | Body lines that start with a dot, and a lone dot (RFC 3977 section 3.1.1). gonn 239 <valid-dot-lines-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @03004F4E4500000000000000054100000001@; STAT 223 0 <valid-dot-lines-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: valid-minimal | same | A minimal valid article (RFC 5536 section 3.1). gonn 239 <valid-minimal-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @030054574F00000000000000057400000001@; STAT 223 0 <valid-minimal-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: valid-optional-headers | same | Optional header fields with valid contents (RFC 5536 section 3.2). gonn 239 <valid-optional-headers-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @03004F4E4500000000000000054000000001@; STAT 223 0 <valid-optional-headers-g2i.37a1f07e91@conformance.test> status). |
| gonn → INN: xref-in-transit | same | An Xref header field from another site (RFC 5537 section 3.6 step 8 and RFC 5536 section 3.2.14). gonn 239 <xref-in-transit-g2i.37a1f07e91@conformance.test>; INN stored it after relay (history @030054574F00000000000000057300000001@; STAT 223 0 <xref-in-transit-g2i.37a1f07e91@conformance.test> status). |
| INN → gonn: body-long-line | same | A body line of 2000 octets (RFC 5537 section 2). INN 239 <body-long-line-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <body-long-line-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: control-cancel | same | A cancel control message for an article neither site has (RFC 5537 section 5.3). INN 239 <control-cancel-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <control-cancel-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: date-future-1h | same | Date one hour in the future (MAY be rejected) (RFC 5537 section 3.6 step 2). INN 239 <date-future-1h-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <date-future-1h-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: date-future-48h | same | Date 48 hours in the future (MUST be rejected) (RFC 5537 section 3.6 step 2). INN 439 <date-future-48h-i2g.37a1f07e91@conformance.test>; gonn refused it too (439 <date-future-48h-g2i.37a1f07e91@conformance.test>). |
| INN → gonn: date-gmt | same | Date with the zone GMT (RFC 5536 section 3.1.1 and Appendix B). INN 239 <date-gmt-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <date-gmt-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: date-missing | same | No Date and no Injection-Date (MUST be rejected) (RFC 5537 section 3.6 step 1). INN 439 <date-missing-i2g.37a1f07e91@conformance.test>; gonn refused it too (439 <date-missing-g2i.37a1f07e91@conformance.test>). |
| INN → gonn: date-numeric-zone | same | Date with a numeric zone, +0100 (RFC 5536 section 3.1.1). INN 239 <date-numeric-zone-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <date-numeric-zone-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: date-obsolete-zone | same | Date with the obsolete zone EST (RFC 5536 section 3.1.1 (obs-zone, RFC 5322 section 4.3)). INN 239 <date-obsolete-zone-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <date-obsolete-zone-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: date-old-100d | same | Date 100 days old, outside a 90-day cutoff interval (RFC 5537 sections 3.3 and 3.6 step 3). INN 439 <date-old-100d-i2g.37a1f07e91@conformance.test>; gonn refused it too (439 <date-old-100d-g2i.37a1f07e91@conformance.test>). |
| INN → gonn: header-8bit | same | Raw UTF-8 in Subject and From (RFC 5536 section 2.2 (header fields are US-ASCII)). INN 239 <header-8bit-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <header-8bit-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: header-duplicate-newsgroups | same | Two Newsgroups header fields, naming different groups (RFC 5536 section 3 (at most once)). INN 439 <header-duplicate-newsgroups-i2g.37a1f07e91@conformance.test>; gonn refused it too (439 <header-duplicate-newsgroups-g2i.37a1f07e91@conformance.test>). |
| INN → gonn: header-duplicate-subject | same | Two Subject header fields (RFC 5536 section 3.1 (exactly one of each)). INN 439 <header-duplicate-subject-i2g.37a1f07e91@conformance.test>; gonn refused it too (439 <header-duplicate-subject-g2i.37a1f07e91@conformance.test>). |
| INN → gonn: header-folded | same | Folded Subject and References, with spaces and tabs (RFC 5536 section 2.2). INN 239 <header-folded-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <header-folded-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: header-long-line | same | A header field line of 1200 octets (RFC 5536 section 2.2 (MAY accept more than 998)). INN 239 <header-long-line-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <header-long-line-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: message-id-no-at | same | A Message-ID without @ (RFC 5536 section 3.1.3). INN 439 <message-id-no-at-i2g.37a1f07e91>; gonn refused it too (439 <message-id-no-at-g2i.37a1f07e91>). |
| INN → gonn: moderated-approved | same | Posted to a moderated group with Approved (RFC 5536 section 3.2.1). INN 239 <moderated-approved-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <moderated-approved-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: moderated-unapproved | same | Posted to a moderated group without Approved (a serving agent must reject it) (RFC 5537 section 3.7 step 5). INN 439 <moderated-unapproved-i2g.37a1f07e91@conformance.test>; gonn refused it too (439 <moderated-unapproved-g2i.37a1f07e91@conformance.test>). |
| INN → gonn: newsgroups-folded | same | Newsgroups folded after a comma (MUST be accepted) (RFC 5536 section 3.1.4). INN 239 <newsgroups-folded-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <newsgroups-folded-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: newsgroups-long | same | A Newsgroups line of about 1300 octets, 80 groups (RFC 5536 sections 2.2 and 3.1.4). INN 239 <newsgroups-long-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <newsgroups-long-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: newsgroups-missing | same | No Newsgroups header field (MUST be rejected) (RFC 5537 section 3.6 step 1). INN 439 <newsgroups-missing-i2g.37a1f07e91@conformance.test>; gonn refused it too (439 <newsgroups-missing-g2i.37a1f07e91@conformance.test>). |
| INN → gonn: newsgroups-uncarried | same | Crossposted to a carried and an uncarried group (RFC 5537 section 3.6). INN 239 <newsgroups-uncarried-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <newsgroups-uncarried-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: path-diagnostic-match | same | A !! diagnostic in Path (RFC 5537 section 3.2.1). INN 239 <path-diagnostic-match-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <path-diagnostic-match-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: path-diagnostic-mismatch | same | A .MISMATCH. diagnostic in Path (RFC 5537 section 3.2.1). INN 239 <path-diagnostic-mismatch-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <path-diagnostic-mismatch-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: path-diagnostic-posted | same | A .POSTED diagnostic in Path (RFC 5537 section 3.2.1). INN 239 <path-diagnostic-posted-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <path-diagnostic-posted-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: path-missing | same | No Path header field (RFC 5536 section 3.1.5 and RFC 5537 section 3.6 step 4). INN 439 <path-missing-i2g.37a1f07e91@conformance.test>; gonn refused it too (439 <path-missing-g2i.37a1f07e91@conformance.test>). |
| INN → gonn: path-own-identity-posted | same | The receiving site's identity after a POSTED diagnostic (RFC 5537 sections 3.2.1 and 3.6). INN 239 <path-own-identity-posted-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <path-own-identity-posted-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: path-own-identity | same | The receiving site's own identity in Path (RFC 5537 sections 3.3 and 3.6). INN 239 <path-own-identity-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <path-own-identity-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: path-tail-with-dots | DIFF | A tail entry with dots (tail-entry is path-nodot) (RFC 5536 section 3.1.5). INN 239 <path-tail-with-dots-i2g.37a1f07e91@conformance.test>; gonn did not store it after relay (STAT 430 No article with that Message-ID). |
| INN → gonn: supersedes | same | Supersedes for an article neither site has (RFC 5537 section 5.4 and RFC 5536 section 3.2.12). INN 239 <supersedes-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <supersedes-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: valid-crosspost | same | Crossposted to two carried groups (RFC 5536 section 3.1.4). INN 239 <valid-crosspost-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <valid-crosspost-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: valid-dot-lines | same | Body lines that start with a dot, and a lone dot (RFC 3977 section 3.1.1). INN 239 <valid-dot-lines-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <valid-dot-lines-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: valid-minimal | same | A minimal valid article (RFC 5536 section 3.1). INN 239 <valid-minimal-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <valid-minimal-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: valid-optional-headers | same | Optional header fields with valid contents (RFC 5536 section 3.2). INN 239 <valid-optional-headers-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <valid-optional-headers-i2g.37a1f07e91@conformance.test> Article exists). |
| INN → gonn: xref-in-transit | same | An Xref header field from another site (RFC 5537 section 3.6 step 8 and RFC 5536 section 3.2.14). INN 239 <xref-in-transit-i2g.37a1f07e91@conformance.test>; gonn stored it after relay (STAT 223 0 <xref-in-transit-i2g.37a1f07e91@conformance.test> Article exists). |
| TAKETHIS replies to the corpus are 239 or 439 (RFC 4644 section 2.5) | same | gonn other: []; INN other: [] |
| fault: one changed article gives exactly one difference | pass | differences: 1, 1 on fault-tail-with-dots: ["INN → gonn: fault-tail-with-dots: valid-minimal changed to end Path in a tail entry with dots (RFC 5536 section 3.1.5). INN 239 <fault-tail-with-dots-i2g.37a1f07e91@conformance.test>; gonn did not store it after relay (STAT 430 No article with that Message-ID)."] |
| transit: HELP | same | gonn 100 Help text follows; INN 100 Legal commands; RFC 3977 section 7.2 wants 100 |
| transit: HEAD of an article the site has | same | gonn 221 0 <transit-commands-gonn.37a1f07e91@conformance.test> Headers follow; INN 221 0 <transit-commands-INN.37a1f07e91@conformance.test> head; RFC 3977 section 6.2.2 wants 221 |
| transit: STAT of an article the site has | same | gonn 223 0 <transit-commands-gonn.37a1f07e91@conformance.test> Article exists; INN 223 0 <transit-commands-INN.37a1f07e91@conformance.test> status; RFC 3977 section 6.2.4 wants 223 |
| transit: STAT of an unknown Message-ID | same | gonn 430 No article with that Message-ID; INN 430 No such article; RFC 3977 section 6.2.4 wants 430 |
| transit: HEAD of a number, no group | same | gonn 412 No newsgroup selected; INN 412 Not in a newsgroup; RFC 3977 sections 3.4 and 6.2.2 wants 412 |
| transit: STAT without an argument, no group | same | gonn 412 No newsgroup selected; INN 412 Not in a newsgroup; RFC 3977 sections 3.4 and 6.2.4 wants 412 |
| transit: CHECK of a Message-ID without @ | same | gonn 438 <transit-no-at.37a1f07e91>; INN 438 <transit-no-at.37a1f07e91> Syntax error in message-ID; RFC 4644 section 2.4 and RFC 3977 section 9.8 wants 238 or 431 or 438 |
| streaming: MODE STREAM | same | gonn 203 Streaming permitted; INN 203 Streaming permitted; RFC 4644 section 2.3 wants 203 |
| streaming: MODE STREAM with an argument | same | gonn 501 MODE STREAM takes no arguments; INN 501 Syntax is: MODE READER; RFC 4644 section 2.3 and RFC 3977 section 3.2.1 wants 501 |
| streaming: CHECK of a new article without MODE STREAM | same | gonn 238 <stream-gonn-new.37a1f07e91@conformance.test>; INN 238 <stream-INN-new.37a1f07e91@conformance.test> Send it; RFC 4644 sections 2.2 and 2.4 wants 238 |
| streaming: TAKETHIS of a new article without MODE STREAM | same | gonn 239 <stream-gonn-new.37a1f07e91@conformance.test>; INN 239 <stream-INN-new.37a1f07e91@conformance.test>; RFC 4644 sections 2.2 and 2.5 wants 239 |
| streaming: CHECK of an article the site has | same | gonn 438 <stream-gonn-new.37a1f07e91@conformance.test>; INN 438 <stream-INN-new.37a1f07e91@conformance.test> Duplicate; RFC 4644 section 2.4 wants 438 |
| streaming: TAKETHIS of an article the site has | same | gonn 439 <stream-gonn-new.37a1f07e91@conformance.test>; INN 439 <stream-INN-new.37a1f07e91@conformance.test>; RFC 4644 section 2.5 wants 439 |
| streaming: TAKETHIS whose article has another Message-ID | DIFF | gonn 439 <stream-gonn-offered.37a1f07e91@conformance.test>; INN 239 <stream-INN-offered.37a1f07e91@conformance.test>; RFC 4644 section 2.5 (finding C9) wants 439. gonn <stream-gonn-offered.37a1f07e91@conformance.test>: STAT 430 No article with that Message-ID; gonn <stream-gonn-inside.37a1f07e91@conformance.test>: STAT 430 No article with that Message-ID; INN <stream-INN-offered.37a1f07e91@conformance.test>: history: not found; INN <stream-INN-inside.37a1f07e91@conformance.test>: history @030054574F00000000000000058D00000001@ |
| streaming: CHECK after the mismatched TAKETHIS, same session | same | gonn 238 <stream-gonn-after.37a1f07e91@conformance.test>; INN 238 <stream-INN-after.37a1f07e91@conformance.test> Send it; RFC 4644 section 2.4 wants 238 |
| streaming: MODE STREAM changes no capability | same | gonn before: VERSION 2, IHAVE, STREAMING; gonn after: VERSION 2, IHAVE, STREAMING; INN before: VERSION 2, IMPLEMENTATION INN 2.8.0 (20261127 prerelease), IHAVE, LIST ACTIVE ACTIVE.TIMES MOTD NEWSGROUPS, STREAMING; INN after: VERSION 2, IMPLEMENTATION INN 2.8.0 (20261127 prerelease), IHAVE, LIST ACTIVE ACTIVE.TIMES MOTD NEWSGROUPS, STREAMING; RFC 4644 section 2.3 |
