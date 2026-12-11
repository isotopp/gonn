# Demo: metabufs on a live site

This guide shows the epic end to end on a scratch site. It covers grouping cycbuffs in a metabuf, sequential writing and the ring horizon, adding a member while the site runs, retiring a member and removing it automatically, the refusal to retire the last active member, `drain` and `cleanup`, and removing a metabuf. `gonn stats` shows the storage metrics at each step.

The output below comes from a run on 2026-12-11 against the integration branch at `b362e10`, including the review fixes. Times and Message-IDs will differ on another run; with the same article sizes, the counts and history IDs repeat.

## Setup

Build gonn, initialise a site, and run it in a second terminal.

```sh
go build -mod=vendor -o gonn .
./gonn init --site ./news
./gonn serve --site ./news
```

Enable the reader service, carry a group, and add a reader who may post to it. The demo posts through `demo-post.py`, which logs in as `demo` over the reader's implicit TLS port and posts numbered articles of about 2 KB each to `local.test`.

```sh
./gonn operator config set --site ./news reader.enabled true
./gonn operator group add --site ./news local.test
printf 'demo-pass\n' | ./gonn user add --site ./news demo --groups 'local.*' --password-file -
```

A new site has one metabuf, `default`, with one member of the same name.

```
$ ./gonn storage buffer list --site ./news
Metabuf	Member	Capacity	Write state	Retained articles
default	default	1 GiB	active	0
```

## 1. Group two cycbuffs in a metabuf

Create a metabuf `news` with two small members, send all groups to it, and publish the change. The new cycbuffs are created by the sync.

```
$ ./gonn storage metabuf add --site ./news news
news	awaiting sync
$ ./gonn storage buffer add --site ./news news1 --size 64KiB --metabuf news
news1	64 KiB	member of metabuf news	awaiting sync
$ ./gonn storage buffer add --site ./news news2 --size 64KiB --metabuf news
news2	64 KiB	member of metabuf news	awaiting sync
$ ./gonn storage rule set --site ./news default --groups '*' --to news
default	awaiting sync
$ ./gonn storage sync --site ./news
synced storage configuration
$ ./gonn storage buffer list --site ./news
Metabuf	Member	Capacity	Write state	Retained articles
default	default	1 GiB	active	0
news	news1	64 KiB	active	0
news	news2	64 KiB	active	0
```

`storage.yaml` now lists the metabuf and points the rule at it:

```yaml
metabufs:
    - name: default
      members:
        - default
    - name: news
      members:
        - news1
        - news2
rules:
    - name: default
      groups: '*'
      to: news
```

## 2. Sequential writing

Post 30 articles. The metabuf fills `news1` first and turns to `news2` once the next article would not fit in `news1`'s turn.

```
$ python3 demo-post.py 1 30 | tail -1
article 30 240 Article received <demo-30-a23d11b9@example.invalid>
$ ./gonn storage buffer list --site ./news
Metabuf	Member	Capacity	Write state	Retained articles
default	default	1 GiB	active	0
news	news1	64 KiB	active	24
news	news2	64 KiB	active	6
$ ./gonn stats --site ./news | grep -E '^storage (metabuf news|news)' | grep -E 'current|fill|horizon:'
storage metabuf news current member: news2
storage metabuf news horizon: 0
storage news1 fill: 97.2%
storage news1 current: no
storage news2 fill: 24.6%
storage news2 current: yes
```

The horizon is `0`: the ring has not overwritten anything yet.

## 3. Wrap and the ring horizon

Post 30 more. `news2` fills, writing turns back to `news1`, and new articles overwrite its oldest ones. Within about 10 seconds the wrap sweep clears the overwritten references and raises the ring horizon to the newest article it overwrote.

```
$ python3 demo-post.py 31 30 | tail -1
article 60 240 Article received <demo-60-7c212aa9@example.invalid>
$ ./gonn storage buffer list --site ./news
Metabuf	Member	Capacity	Write state	Retained articles
default	default	1 GiB	active	0
news	news1	64 KiB	active	24
news	news2	64 KiB	active	24
$ ./gonn stats --site ./news | grep -E '^storage metabuf news (current|horizon)'
storage metabuf news current member: news1
storage metabuf news horizon: 12
storage metabuf news horizon arrived: 2026-12-11T10:58:14Z
```

## 4. Add a member while the site runs

Add `news3` and sync. The new member goes in at the write point, after the current member `news1`, so the next articles go to it and the oldest articles, in `news2`, keep their place in the ring.

```
$ ./gonn storage buffer add --site ./news news3 --size 64KiB --metabuf news
news3	64 KiB	member of metabuf news	awaiting sync
$ ./gonn storage sync --site ./news
synced storage configuration
$ python3 demo-post.py 61 2 | tail -1
article 62 240 Article received <demo-62-edca3288@example.invalid>
$ ./gonn storage buffer list --site ./news
Metabuf	Member	Capacity	Write state	Retained articles
default	default	1 GiB	active	0
news	news1	64 KiB	active	24
news	news3	64 KiB	active	2
news	news2	64 KiB	active	24
```

## 5. Retire a member and remove it automatically

Retire `news1` and mark it for automatic removal. No article moves. Its articles age out passively: they expire once the ring horizon passes them or they reach the posting cutoff, whichever comes first.

```
$ ./gonn storage buffer retire --site ./news news1
retired cycbuff news1
$ ./gonn storage buffer remove --site ./news --automatic news1
cycbuff news1 will be removed when empty (24 article references remain)
$ ./gonn storage buffer list --site ./news
Metabuf	Member	Capacity	Write state	Retained articles
default	default	1 GiB	active	0
news	news1	64 KiB	retired, auto-remove	24
news	news3	64 KiB	active	2
news	news2	64 KiB	active	24
```

Post 50 more articles, which is more than one turn of the two remaining members. As the ring overwrites articles filed after `news1`'s, the horizon passes them, the wrap sweep clears them, and the sweep deletes the empty `news1`:

```
$ python3 demo-post.py 63 50 | tail -1
article 112 240 Article received <demo-112-ebbb1c70@example.invalid>
$ ./gonn storage buffer list --site ./news
Metabuf	Member	Capacity	Write state	Retained articles
default	default	1 GiB	active	0
news	news3	64 KiB	active	24
news	news2	64 KiB	active	24
$ ./gonn stats --site ./news | grep -E '^storage metabuf news (current|horizon:)'
storage metabuf news current member: news3
storage metabuf news horizon: 64
```

The daemon log records the removal:

```
INFO removed cycbuff marked for automatic removal cycbuff=news1
```

## 6. The last active member cannot be retired

Retire `news2`. Retiring `news3` as well is refused, because a rule still sends articles to `news` and `news3` is its last active member.

```
$ ./gonn storage buffer retire --site ./news news2
retired cycbuff news2
$ ./gonn storage buffer retire --site ./news news3
gonn: redirect active storage rule "default" before retiring cycbuff "news3", the last active member of metabuf "news"
```

## 7. Drain and clean up

`drain` expires a retired member's articles at once and clears their references. Retire the unused `default` cycbuff too; it holds no articles, so it is ready for removal straight away. `cleanup` removes every cycbuff that is ready.

```
$ ./gonn storage buffer retire --site ./news default
retired cycbuff default
$ ./gonn storage buffer drain --site ./news news2
expired 24 article(s) in cycbuff news2
$ ./gonn storage buffer list --site ./news
Metabuf	Member	Capacity	Write state	Retained articles
default	default	1 GiB	retired, ready for removal	0
news	news3	64 KiB	active	24
news	news2	64 KiB	retired, ready for removal	0
$ ./gonn storage buffer cleanup --site ./news
removed cycbuff default
removed cycbuff news2
$ ./gonn storage buffer list --site ./news
Metabuf	Member	Capacity	Write state	Retained articles
default	-	-	-	-
news	news3	64 KiB	active	24
```

Posting still works, into `news3`.

## 8. Remove the empty metabuf

```
$ ./gonn storage metabuf remove --site ./news default
default	removal awaiting sync
$ ./gonn storage sync --site ./news
synced storage configuration
$ ./gonn storage buffer list --site ./news
Metabuf	Member	Capacity	Write state	Retained articles
news	news3	64 KiB	active	24
```

## 9. Storage metrics

`gonn stats` now shows one metabuf with one member:

```
$ ./gonn stats --site ./news | grep '^storage'
storage metabuf news members: news3
storage metabuf news articles: pending
storage metabuf news oldest arrived: 2026-12-11T10:58:26Z
storage metabuf news oldest posted: 2026-12-11T10:58:26Z
storage metabuf news newest arrived: 2026-12-11T10:58:39Z
storage metabuf news newest posted: 2026-12-11T10:58:39Z
storage metabuf news current member: news3
storage metabuf news horizon: 64
storage metabuf news horizon arrived: 2026-12-11T10:58:26Z
storage news3 state: active
storage news3 capacity bytes: 65536
storage news3 fill: 100.0%
storage news3 articles: pending
storage news3 oldest arrived: 2026-12-11T10:58:26Z
storage news3 oldest posted: 2026-12-11T10:58:26Z
storage news3 newest arrived: 2026-12-11T10:58:39Z
storage news3 newest posted: 2026-12-11T10:58:39Z
storage news3 current: yes
storage news3 auto-remove: no
storage news3 ready for removal: no
```

The article counts are refreshed in the background, once a minute by default, and read `pending` until a cycbuff's first count. One refresh later:

```
$ ./gonn stats --site ./news | grep 'articles:'
storage metabuf news articles: 24
storage news3 articles: 24
```
