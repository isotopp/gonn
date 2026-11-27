# innfeed — deliver articles to subscribing peers

Once innd has selected the destinations, innfeed is the NNTP client responsible for reaching them. Its normal input is a stream of lines such as `@token@ <a@example.test> east west` where the first field stands for a real storage token. A filename is also valid. The site names select peer definitions and each has its own delivery outcome. The article body remains in the spool until retrieved for transfer. See the [activation map](user-stories.md) and [file catalogue](configuration.md).

## Input and destination selection

| ID | User story and acceptance criterion | Definition of done |
|---|---|---|
| OUT-01 | As a feed producer, I can queue an article for the exact peers named on its channel record. | Send two lines on stdin, one for east and west, the other for east alone. Capture both IDs at east and only the first at west. |
| OUT-02 | As a batch producer, I can reference articles by pathname or by storage token. | Submit the same fixture format with a real path for one ID and a token for another. Decode the received NNTP articles and compare their IDs, bodies and dot-leading lines with the originals. |
| OUT-03 | As an operator, I can deliver from a growing funnel file and rotate it. | Start on a named file, append a record after EOF and observe delivery. Rename it, flush the writer, create its replacement and send SIGALRM. Verify a record appended to the replacement reaches its peer. |
| OUT-04 | As an operator, I can drain existing backlog as a finite job. | Put two known records in the peer batch, start with -x and no live producer, and verify both offers and eventual exit with the peer responding successfully. |
| OUT-05 | As an operator, I can recover a record naming an unmanaged peer. | Route one record to an unknown site with dynamic binding off. Inspect the innfeed-dropped file after exit for its article and peer, then process the saved work with procbatch against a configured destination. |
| OUT-06 | As an operator using dynamic binding, I can use an unconfigured site label as its network name. | Start with -y, a configured baseline peer and global defaults. Submit a record for a second resolvable site and observe an offer there under the defaults. |
| OUT-07 | As an operator, I can select the destination address independently of its routing label. | Map east to a loopback peer using ip-name and port-number. Configure the source address and verify the remote endpoint sees that source and receives the article labelled east. |

## Peer conversation

| ID | User story and acceptance criterion | Definition of done |
|---|---|---|
| OUT-08 | As a password-protected peer, I can require credentials before accepting articles. | Challenge the configured username, accept its PASS and observe a subsequent offer. Reject login on a fresh session and verify the delivery is never counted as accepted. |
| OUT-09 | As a legacy peer, I can receive an article over IHAVE when streaming is disabled or unavailable. | Decline MODE STREAM, reply 335 to IHAVE and 235 after the body. For a second ID reply 435 at offer time and observe no body. Repeat with streaming disabled locally. |
| OUT-10 | As a streaming peer, I can request only the articles I need. | Accept MODE STREAM. With no-check disabled, answer one CHECK with 238 and another with 438. Observe TAKETHIS and its complete article only for the wanted ID, then acknowledge with 239. |
| OUT-11 | As a busy peer, I can accept pipelined offers with a bounded number outstanding. | Set max-queue-size to a small value on one streaming connection. Delay replies while submitting more records than that limit. Observe multiple offers up to the configured bound, then reply and verify progress and correct ID attribution. |
| OUT-12 | As a peer that accepts most traffic, I can receive articles directly under the configured no-CHECK thresholds. | Supply enough acceptances to cross no-check-high and observe direct TAKETHIS. Supply enough rejections to cross no-check-low and observe CHECK resume. With high set to 100, expect checked offers throughout. |
| OUT-13 | As an operator, I can distinguish permanent rejection from temporary deferral. | Reply 439 after one TAKETHIS and 431 to another ID's CHECK. Accept the next offer for the deferred ID. Only the deferred ID is offered again. Repeat using the IHAVE equivalents 437 and 436. |
| OUT-14 | As a feed operator, I can discard a peer's deferred work when that peer is configured for it. | Enable drop-deferred, return 431, then accept a later ID on the same peer. Verify the later ID arrives and the deferred one is absent from subsequent offers and drained backlog. |
| OUT-15 | As a downstream site, I can receive new traffic while another destination is disconnected. | Hold west offline and allow east to accept. Submit a common record followed by an east-only record. East receives both before west returns. Restore west and verify it receives its pending ID. |
| OUT-16 | As an operator, I can retry an interrupted transfer without treating it as acknowledged. | Drop the connection after reading a body but before sending its final reply. On reconnect accept or refuse the repeated ID as already known. Confirm the record settles and the peer stores one article. |
| OUT-17 | As an operator, I can limit parallel delivery and have idle or stalled connections recover according to policy. | Configure zero initial connections and a finite maximum. Verify the first queued article triggers connection, concurrent connections stay within the cap under load, and a peer withholding replies is retried after the configured timeout and reconnect delay. |
| OUT-18 | As an operator, I can account for an article that expired before delivery. | Queue a token, remove its article, then drain beside a live token. Expect a missing count for the expired record, no substituted body and successful delivery of the live article. |

## Backlog and operations

| ID | User story and acceptance criterion | Definition of done |
|---|---|---|
| OUT-19 | As an operator, I can carry undelivered work across an orderly restart. | With backlog enabled and the peer offline, submit records until they are spooled, stop cleanly, restore the peer and restart. Every still-retrievable queued ID reaches the peer. |
| OUT-20 | As a batch operator, I can import a peer-named batch without editing active backlog files. | Put a batch named for the peer in backlog-directory with token, ID and extra site fields. Observe pickup and delivery only to that batch's peer. Start a competing instance on the same peer and verify the lock protects its backlog. |
| OUT-21 | As an operator, I can bound disk use for a slow peer. | Configure a small backlog-limit and factor, queue numbered records during an outage and exceed the threshold. Verify the backlog retains complete newest lines within the limit and those records replay. |
| OUT-22 | As an operator, I can disable durable backlog for one destination. | Set no-backlog on east alone and force both east and west to spool. After orderly restart, west's disk-backed records replay and east's discarded records do not. |
| OUT-23 | As an operator, I can apply peer membership changes to a running feeder. | Replace one peer with another and send SIGHUP. Observe the removed peer's connections close, delivery to the new peer and log reopening. The existing backlog directory stays in use. |
| OUT-24 | As a supervisor, I can end a channel session cleanly. | In normal drain mode, close the producer pipe during a transfer, acknowledge at the peer and observe QUIT and process exit. Repeat with SIGTERM and check unfinished spooled work after restarting. |
| OUT-25 | As an operator, I can distinguish what each peer accepted, refused, rejected or missed. | Drive one known instance of each outcome, inspect peer statistics and the status file, and reconcile counts with the recorded transcript. Send SIGINT and verify a diagnostic snapshot is written without ending service. |
| OUT-26 | As a feed operator, I can prefer older queued articles on a recovering peer. | Enable backlog-feed-first, provide a ready backlog and then live input with one delivery connection. Once both sources are available, observe old backlog records offered before the waiting live records. |
| OUT-27 | As an operator, I can discover and replace peer addresses without changing the newsfeeds label. | With controlled DNS and short dns-retry and dns-expire intervals, queue a record for an initially unresolved peer, then publish its address. Observe delivery to that address. Change the record and verify a subsequent fresh connection reaches the replacement after cache expiry. |

The [delivery manual](../../doc/pod/innfeed.pod) defines record formats, backlog filenames, signals, modes and counters. The [configuration reference](../../doc/pod/innfeed.conf.pod) defines peer defaults, thresholds and reload semantics. The [sample routing file](../../samples/newsfeeds.in) shows the producer contract. imapfeed is a separately named optional delivery variant using LMTP for articles and IMAP for control operations.
