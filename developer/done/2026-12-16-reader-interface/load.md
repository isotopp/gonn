# What web readers cost the feed

Measured on 2026-12-16 for US-13 and US-14 (T-18), on the Apple M5 Max (18 cores, 128 GB, internal SSD) with macOS. Articles were still in SQLite, except in the section [On the article store](#on-the-article-store), whose numbers count now.

## Result

- **Taking articles: no loss.** With 50 people in a hurry beside it, gonn took 16,975 articles a second, and 16,869 with nobody. All twelve runs were within 1.6 %.
- **Relaying: about 3 to 4 % slower.** The 50 people cost 3.3 % in the median of 18 pairs of runs. Single pairs are between 23 % slower and 5 % faster, so no single comparison shows it, but 14 of 18 are slower. It very probably comes from large menus and from marking whole groups read on the old store, and is left for the new one.
- **The 50 people hardly wait.** Half of their requests took 1 ms, 99 % less than 80 ms, the slowest 0.4 s. None was refused.
- **On this store, one user can slow the feed down by 94 %,** if he asks for menus without a pause. The cause is the old store, and nothing was repaired for it. This must be measured again on the new one.
- **The limits hold.** Refusals come in 4 to 14 ms in the median, memory stayed below 400 MB, and the feed went on.
- **One defect was found and repaired:** forty users who ask without a pause took all 64 places of the site, and everybody else was refused. Now the second half of the places is for users who have no request running.

## Method

`make reader-load` runs `TestReaderLoad` (`tests/web_readers_test.go`). Each run starts real daemons on new sites, as release builds, with syncs. A peer feeds 400,000 articles of 2 KB over 4 TLS connections into 500 groups with uneven traffic, with random Message-IDs. Six in seven articles answer one of the last hundred of their group. It is the load of `make load` and `make relay-load`, apart from the threads: without them a menu would show one thread.

The runs take turns, and every other round goes backwards. The rate counts from the first article. For relaying it ends when the peer's queue is empty.

### The people

Each has an account, 20 subscribed groups, busy and quiet ones alike, a session, and an HTTPS connection (HTTP/2) of his own. He begins within two seconds of the feed and repeats this until it ends:

| Request | Pause after it |
|---|---|
| The list of groups | 0.5 to 1.5 s |
| The menu of one with unread articles | 1 to 3 s |
| Up to five articles are marked selected | – |
| Each of them is read, | 1 to 3 s |
| and then marked read | – |
| After one visit in five, he answers the last article | 2 to 4 s before it |
| The rest of the group is marked read | 0.5 to 1.5 s |

That is about one request a second for each person, 48 a second for all. After a refusal he waits for `Retry-After` and up to half as long again, and gives up after three attempts. Every request is timed from sending it to the last byte of the answer.

### The greedy users

For the limits there are others besides, who ask for the menu of the busiest group, with up to 5,000 articles, again and again. They do not wait after an answer, nor after a refusal. The feed then ends after 30 seconds, since otherwise it takes very long.

## Numbers

### Taking articles

Articles a second. All runs in their order, with the load average before each.

| | Median | Runs | CPU time | Largest memory | Load average |
|---|---|---|---|---|---|
| Nobody reads | 16,869 | 16,936, 16,955, 16,871, 16,868, 16,847, 16,751 | 77 s | 185 MB | 10.0, 6.3, 6.3, 6.0, 5.6, 4.1 |
| 50 people read | 16,975 | 17,022, 16,999, 16,766, 16,923, 17,013, 16,951 | 78 s | 298 MB | 7.7, 6.6, 5.8, 5.8, 5.4, 4.1 |

**What these runs could not have shown:** a loss below about 1.5 %, and what happens in a group that has been filling for months.

### Relaying to a second gonn

The batch of five rounds that other work disturbed least:

| | Median | Runs | CPU time | Largest memory | Load average |
|---|---|---|---|---|---|
| Nobody reads | 10,174 | 10,174, 10,568, 10,429, 9,628, 9,684 | 138 s | 204 MB | 3.5, 8.3, 7.6, 8.3, 10.4 |
| 50 people read | 9,774 | 10,087, 9,748, 10,095, 9,774, 9,332 | 153 s | 322 MB | 7.7, 10.6, 8.0, 6.8, 12.5 |

Readers had cost 3.9 % here, which is less than the spread of 9 % between the runs with nobody. So I measured 13 more pairs. Tests of other sessions and a backup ran meanwhile, at load averages of 4 to 39. The change in each pair of neighbouring runs:

| Batch | Change with readers |
|---|---|
| 1, the table above | −0.6, −7.5, −3.1, +1.5, −3.5 % |
| 2, stopped after one pair | −13.3 % |
| 3 | −22.5, −3.0, −14.5 % |
| 4, stopped after two pairs | −0.9, −13.9 % |
| 5 | −15.1, +5.3, −0.9, −4.9, −11.4 % |
| 6, on a very busy machine | +0.5, +2.2 % |

The median is −3.3 % and the mean −5.9 %. (These pairs count the second in which the test makes its articles; the table does not.) gonn used 3 to 29 % more CPU time in every pair.

**The cause.** In batch 6 there were also people who asked for menus of at most 50 articles and did not mark the rest of a group read. Everything else was the same. The machine was too busy for the rates to say anything; the CPU time of gonn depends less on that:

| | Nobody | Such people | The usual people |
|---|---|---|---|
| CPU time, two rounds | 161, 174 s | 163, 171 s | 186, 203 s |
| Articles a second | 5,896, 4,924 | 6,829, 6,187 | 5,883, 4,990 |

So the cost is in the large menus and the large ranges, which make thousands of queries each. It is not in the posts either: in batches 3 and 4, people who did not post cost no less. The next section shows why such queries slow the feed. Relaying suffers and taking does not, perhaps because relaying reads each article again and keeps a queue, also in SQLite; I did not look further.

**What these runs could not have shown:** whether it is 1 % or 8 %.

### What the people saw

| Request | While taking: number | Median | 99 % | Slowest | While relaying: number | Median | 99 % | Slowest |
|---|---|---|---|---|---|---|---|---|
| Groups | 649 | 1.3 ms | 6 ms | 12 ms | 854 | 2.3 ms | 10 ms | 18 ms |
| Menu | 613 | 7.3 ms | 93 ms | 117 ms | 822 | 13 ms | 233 ms | 332 ms |
| Article | 2,355 | 0.4 ms | 2 ms | 7 ms | 3,255 | 0.6 ms | 3 ms | 7 ms |
| Marks | 2,717 | 0.8 ms | 4 ms | 9 ms | 3,900 | 1.2 ms | 7 ms | 28 ms |
| Rest of a group marked read | 359 | 3.4 ms | 98 ms | 104 ms | 629 | 10 ms | 145 ms | 379 ms |
| Post | 59 | 34 ms | 114 ms | 114 ms | 139 | 53 ms | 121 ms | 142 ms |
| All | 6,752 | 0.7 ms | 30 ms | 117 ms | 9,599 | 1.2 ms | 76 ms | 379 ms |

No request was refused and none was without an answer. The menus had about 300 articles on average and up to 5,000 (counted while relaying). These are smaller than those in [`menu-load.md`](menu-load.md), and 50 people with pauses seldom ask at the same moment. That is why the times are so much better than there.

### At the limits

Three runs each, with the 50 people beside the greedy users. Load average 13 to 18 before the runs; most of that is the run before.

| | One user with 100 requests at once | 40 users with 8 at once each |
|---|---|---|
| Articles taken a second | 1,044, 1,056, 1,049 | 406, 411, 408 |
| Largest memory | 332 MB | 389 MB |
| Greedy menus answered | 1,689 | 6,368 |
| Refused | 467,129 with `429` | 5,929,502 with `503` |
| Time of a refusal: median, 99 %, slowest | 14, 91, 273 ms | 4, 26, 119 ms |
| The 50 people: answered | 4,696 | 4,930 |
| Refused | none | none |
| Median, 99 %, slowest | 7, 147, 592 ms | 111, 749, 3,702 ms |

- **Others and the feed go on,** but the feed is 94 and 98 % slower.
- **Memory is bounded.** Without greedy users it was 185 to 334 MB.
- **A refusal is quick, but not for nothing:** gonn first finds the session in the user's database, which has one connection. So the 100 requests of one user wait for each other, and those of 40 users do not.

### Why the feed is so slow then

The refusals are not the cause. These are single runs of 20 seconds, with one greedy user and nobody else:

| The user asks for | At once | Articles taken a second |
|---|---|---|
| (nobody) | – | about 16,900 |
| A menu of 5,000 | 1 | 6,723 |
| A menu of 5,000 | 8, so no refusals | 1,173 and 989 |
| His session, which costs little | 100; 22,000 answers and refusals a second | 12,620 |

A menu on this store makes thousands of small queries. For each, SQLite allocates and frees memory, and its Go port (`modernc.org/libc`) does that for the whole process under one lock. In a sample of the daemon's threads during such a run, waiting for that lock was the largest item of gonn's own work. The filing writer needs it too. `menu-load.md` had found the many locks on the file; this comes on top.

So this is the known weakness of the old store, seen from the side of the feed. It was not repaired (D-33). The new store does not keep articles in SQLite, so filing no longer waits for this lock.

## The defect: greedy users kept everybody out

With 40 greedy users, the first version of the limits let almost nobody else in. Whoever asks most often gets the next free place, and the greedy users asked 50,000 times a second. Eight such users are enough to fill 64 places.

| The 50 people, in 30 s | Answered | Refused |
|---|---|---|
| Before, three runs | 2, 0, 1 | 1,018, 1,095, 1,009 |
| After, two runs in turns with the last two | 1,792, 1,541 | 0, 0 |

Now a user who has a request running gets no other while all users together have 32 or more. So greedy users share the first half of the places, and in the second half each has at most one. It takes 64 accounts at once to keep others out. `TestABusySiteGivesEachUserOnePlace` holds it.

## On the article store

Repeated on 2026-12-17, with 1,500,000 articles a run. Articles are in Pebble now. Other work ran on the machine, so single rates vary by up to a half.

| Load | Articles/s, median | All runs, in order | CPU time of gonn, median | Largest memory | Load average before each run |
|---|---|---|---|---|---|
| ingest, nobody reads | 55725 | 58033, 54259, 55725 | 145 s | 513 MB | 19.10, 25.07, 27.60 |
| ingest, readers | 50599 | 45775, 52927, 50599 | 154 s | 944 MB | 16.06, 21.89, 30.25 |
| relay, nobody reads | 15410 | 13580, 19572, 15410 | 292 s | 734 MB | 26.38, 14.93, 59.43 |
| relay, readers | 13059 | 12163, 24664, 13059 | 321 s | 929 MB | 33.74, 24.71, 34.79 |
| ingest, readers and 1 user with 100 at once | 11626 | 11626, 12675, 8832 | 403 s | 1403 MB | 20.84, 24.46, 31.57 |
| ingest, readers and 40 users with 8 at once each | 2311 | 2317, 2199, 2311 | 342 s | 1009 MB | 19.54, 39.54, 35.22 |

- **50 people cost about a tenth,** 9 % while taking and 15 % while relaying in the median. The spread of single runs is larger. None of their requests was refused; half took about 1 ms, and 99 % less than 70 ms.
- **One greedy user still cost the feed 79 %,** more than the third that was set as the mark for a limit of its own. The menus took the processors.

**Repaired:** all menus together now read at most half as many articles at once as there are processors. They take turns for each article, so a small menu does not wait for large ones to end. Six pairs of runs with 50 people and one greedy user, before and after:

| Articles a second | |
|---|---|
| Before | 14,607, 9,542, 15,216, 11,608, 14,572, 15,556 |
| After | 12,076, 35,090, 35,005, 35,013, 35,034, 35,954 |

The first pair ran beside other work. In the last three, gonn used 520 to 539 s of CPU time instead of 1,221 to 1,272 s. All runs of the comparison after the repair:

| Load | Articles/s, median | All runs, in order | CPU time of gonn, median | Largest memory | Load average before each run |
|---|---|---|---|---|---|
| ingest, nobody reads | 59296 | 75006, 43587 | 136 s | 617 MB | 9.81, 26.03 |
| ingest, readers | 55696 | 75031, 36361 | 145 s | 899 MB | 9.71, 29.73 |
| ingest, readers and 1 user with 100 at once | 35557 | 42742, 28372 | 338 s | 1301 MB | 11.16, 26.19 |
| ingest, readers and 40 users with 8 at once each | 14357 | 19420, 9294 | 269 s | 1200 MB | 16.07, 19.22 |

One greedy user now costs about 40 %, and forty cost about 76 %, where it was 96 %. That leaves more than a text feed needs. The price is paid by many who open large menus at the same moment ([numbers](menu-load.md#with-the-limit-for-all-menus)).

## How to repeat it

```sh
make reader-load                             # everything, 3 rounds, about 15 minutes
make reader-load KINDS=ingest RUNS=6         # one part: ingest, relay or limits
make reader-load ARTICLES=1500000            # on the new article store
GONN_LOAD_BINARY=/path/to/gonn make reader-load KINDS=relay RUNS=5
```

The tables at the end are those of this page. Data go to a temporary directory and are deleted. `READERS` changes the number of people. The [handbook](../../../docs/handbook/14-performance.md#readers-of-the-web-newsreader-beside-a-load) has the other options, and `READERS` and `GREEDY` for `make load`.

**On the new store,** the feed is several times faster, so 400,000 articles are over in a few seconds, before anybody has finished a visit. A run should take at least 25 seconds: raise `ARTICLES`. The test keeps all articles in memory, about 2.5 KB each. The faster feed also fills the groups faster, so the menus are larger. Compare with and without readers on one store, not the readers' times between the stores.

**What to look at then:**

- Is there still a loss with 50 people when relaying? The peers' queues stay in SQLite.
- How much does one greedy user cost now? If it is still more than about a third, a menu needs a limit of its own, such as two at once for a user.

## Not measured

- A quiet machine, Linux, and a site with a large history (`PREFILL` works here too).
- Real articles, attachments, and rules.
- The cost of the simulated people themselves, who run on the same machine as gonn.
- Clients that stop reading: T-17 has tests for them.
