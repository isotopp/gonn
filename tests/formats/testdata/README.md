# Stores made by a release

`v0.10.0/` has the files that gonn v0.10.0 (commit `60d871dc`) writes. The test beside this directory opens a copy of them, to notice when gonn can no longer read what is on the disks of its users.

| File | What it is |
|---|---|
| `first.cycbuff` | A buffer of 64 KiB, closed cleanly. Its third article runs over the end and overwrites the first. |
| `second.cycbuff` | A buffer of 64 KiB that was in use when gonn was killed, and was used again after that. |
| `articles.pebble/` | The article store for the articles in both. One week of its history has expired. |
| `queue/` | The queue of a peer with one segment, and the progress of the delivery. |

Everything in them is invented. The "key" of the owner of a post is a text that says so.

## How they were made

By the program in `make/`, which uses the packages of the release. In the repository:

```sh
git worktree add --detach /tmp/gonn-v0.10.0 v0.10.0
mkdir -p /tmp/gonn-v0.10.0/tests/formats/testdata
cp -R tests/formats/testdata/make /tmp/gonn-v0.10.0/tests/formats/testdata/
(cd /tmp/gonn-v0.10.0 && CGO_ENABLED=0 go run -mod=vendor ./tests/formats/testdata/make /tmp/stores)
git worktree remove --force /tmp/gonn-v0.10.0
```

`/tmp/stores` is then what `v0.10.0/` is here, but for the identities of the two buffers, which are random. They are in the article store and in the queue too, and in the test.

## When a format changes

Do not make these files again to have the test pass: stores in use do not change with them. Give the store a version number and gonn a way to update it. A store without a number is the first version. Keep these files as an example of it, and add new ones beside them.
