# A news site with two peers and three readers

`news.example.com` carries a discussion group, a high-volume weather feed and a staff group. The administrator wants three days of discussion history on disk and a fixed space budget for weather articles. The site keeps discussion bodies together in time-based CAF files and writes the weather feed to one reusable CNFS buffer. Both groups are read through the same NNTP interface.

## Who connects to whom

| Host | Example address | Role on TCP 1119 |
|---|---|---|
| news.example.com | 192.0.2.10 | innd owns the shared listener. It receives peer transfers itself and hands reader connections to nnrpd. innfeed makes outbound connections from this address. |
| peer-a.remote.example.com | 192.0.2.11 | Can send discussion and bulk articles to the site. Subscribes to discussion. Accepts streaming delivery. |
| peer-b.remote.example.com | 192.0.2.12 | Subscribes to discussion and bulk via IHAVE. An incoming connection from B goes to reader service. |
| reader.example.com | 192.0.2.20 | Starts as a guest. Alice and Bea authenticate here to obtain posting rights. |

The addresses are examples for an isolated network. Assign them to the corresponding test hosts or interfaces and supply these name-to-address mappings in the test environment. The peer simulators or remote INN installations must listen on 1119, accept feeds from 192.0.2.10 and use their full hostnames in Path. For an inbound test from A, its connection must originate at 192.0.2.11.

## Files and setup

These files overlay a fresh INN installation under `/srv/news`. Start with the installed directories and ancillary files. The news service account needs write access to its database, spool, run and log directories. Install the files below in `/srv/news/etc` before starting the site. If using another prefix, adjust the paths in inn.conf, newsfeeds, readers.conf and cycbuff.conf together.

| File | What it illustrates |
|---|---|
| [inn.conf](etc/inn.conf) | Site identity, shared listener, local injection, hisv6 history, tradindexed overview and class-based expiry. Overview stores per-group summaries. Article bodies go to the methods in storage.conf. |
| [incoming.conf](etc/incoming.conf) | Source address identifies A as the incoming peer. Its group subscription on the return path is independent. |
| [newsfeeds](etc/newsfeeds) | Each Tm entry selects a destination. The Tc channel starts innfeed and sends one record containing storage token, Message-ID and matching site labels. The staff poison pattern vetoes a staff crosspost on either external route. |
| [innfeed.conf](etc/innfeed.conf) | Maps those labels to actual peers. A uses checked streaming offers when supported. B uses IHAVE. Each peer can accumulate its own backlog. |
| [readers.conf](etc/readers.conf) and [readers.passwd](etc/readers.passwd) | The reader subnet gets a guest identity. The ckpasswd helper can replace it with a named account. The example password file uses SHA-512 crypt, which the test host's crypt implementation must support. |
| [storage.conf](etc/storage.conf) | The first matching rule assigns class 20 (CNFS) to any article filed in example.bulk. Class 10 (timecaf) catches everything else. A crosspost is assigned one storage class. |
| [cycbuff.conf](etc/cycbuff.conf) | Names an 8 MiB cyclic buffer and groups it into the BULK pool referenced by class 20. |
| [expire.ctl](etc/expire.ctl) | Class 10 articles expire on the maintenance pass after three days from arrival. CNFS recycles space as it fills. History remembers an expired ID within the 11-day remember window measured from posting time. |

On a **fresh, empty instance**, as the news service account:

1. Create the CNFS backing file once at the configured size. With an empty `/srv/news/spool/cycbuff` directory, run `dd if=/dev/zero of=/srv/news/spool/cycbuff/bulk1 bs=1024 count=8192`. Reinitializing an existing buffer would erase its articles.
2. Keep the installed minimal active catalogue (including control, control.cancel and junk). Initialize fresh hisv6 history in `/srv/news/db` with `touch history` and `/srv/news/bin/makedbz -i -o`. Set `INNCONF=/srv/news/etc/inn.conf` in the service environment if the installation uses another compiled-in config location.
3. Run `/srv/news/bin/innconfval -C`, `/srv/news/bin/innd -s` for newsfeeds, and `/srv/news/bin/innfeed -C` for delivery configuration. Start the site with `/srv/news/bin/rc.news start`.
4. Create the three writable groups on the running server. This lets innd update the catalogue, creation times and overview together.

```sh
/srv/news/bin/ctlinnd newgroup example.discuss y
/srv/news/bin/ctlinnd newgroup example.bulk y
/srv/news/bin/ctlinnd newgroup example.staff y
```

## Three posts, three observable outcomes

Connect a newsreader from 192.0.2.20. Alice's fixture login is `alice` / `alice-example`; Bea's is `bea` / `bea-example`. The guest can read discussion and bulk. Alice can also post to discussion. Bea can read and post to all three groups. For a raw NNTP check, authenticate with AUTHINFO USER and AUTHINFO PASS, issue POST, wait for 340, send the indicated file with NNTP CRLF line endings, then send a single period on its own line. A successful post returns 240. Use the supplied IDs once per fresh site.

| Submit as | Input | Expected local result | Expected outbound result |
|---|---|---|---|
| Alice | [Discussion](posts/discussion.txt) | Class 10. The guest can retrieve the article in example.discuss. | A and B both receive it. A gets CHECK followed by TAKETHIS when wanted. B gets IHAVE and receives the body after 335. |
| Bea | [Weather crosspost](posts/bulk-crosspost.txt) | Class 20. Each named group gets a local number. Both numbers retrieve the same Message-ID and body from CNFS. | Both peers get one copy. A qualifies through example.discuss even though it has no subscription to example.bulk. |
| Bea | [Staff rota](posts/staff.txt) | Class 10. Bea can retrieve it. The guest and Alice cannot select example.staff or retrieve this staff-only article by ID. | Neither peer receives a feed record for it. |

After these posts, run the following as the news user. Compare the token descriptions and retrieved text. The weather article has one token even though its Xref names two groups.

```sh
cd /srv/news/bin
discussion=$(./grephistory '<discussion-1@news.example.com>')
weather=$(./grephistory '<weather-1@news.example.com>')
./sm -c "$discussion"
./sm -c "$weather"
./sm "$weather"
```

## Change one condition

| What to exercise | Action and expected observation |
|---|---|
| Reader rights | From a guest session, try to post. From Alice's session, submit a fresh staff-only post. Neither publishes an article. Bea can submit the same kind of post. |
| Source and loop suppression | From A, offer a fresh, valid discussion article via IHAVE with A's hostname in Path and a current Date. Expect 335 then 235. B receives it, A gets no return offer, and repeating IHAVE for the same ID gets 435. |
| Independent subscriptions | As Bea, post a fresh article addressed solely to example.bulk. Only B receives it. Crosspost a different ID to example.discuss and example.staff. The staff poison suppresses both external deliveries. A reader with access to example.discuss can still read that crosspost locally. |
| Outage and recovery | Keep B offline while posting a fresh discussion article. A can accept it immediately. Let B's work reach its backlog, restore B while the body still exists, and observe delivery by IHAVE. The backlog carries a reference to the shared spool. |
| Space-driven expiration | Starting with the weather crosspost, inject enough distinct bulk articles to overwrite its region of the 8 MiB buffer. The old token stops resolving. ARTICLE fails by ID and by either group number. A recent bulk article and the unexpired class 10 discussion remain readable. |
| Time-driven expiration | In a separate run, keep the buffer below capacity. After the class 10 article passes three days of age, run normal daily expiry. Its body disappears, the class 20 article remains readable, and a repeat peer offer of the expired discussion ID within the remember window is refused. |

The [system stories](../user-stories.md) give the integration criteria. These examples exercise CFG-08 (first matching storage rule), IN-20/21/23 (routing), OUT-09/10/15 (delivery), RD-06/16/22 (reading and posting), and SYS-06/13/14 (retention). [Storage methods](../../../doc/pod/storage.conf.pod) · [CNFS provisioning](../../../doc/pod/cycbuff.conf.pod) · [Class-based expiration](../../../doc/pod/expire.ctl.pod).
