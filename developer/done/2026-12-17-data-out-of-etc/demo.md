# Demo: data out of `/etc`

Shows every change an operator can see, on a Mac or on Linux, without root and without a container. It takes about ten seconds. For the container, follow [chapter 18](../../../docs/handbook/18-containers.md#create-the-site) and [its backup](../../../docs/handbook/18-containers.md#backup), or run `make image` and `make image-test`.

You need Go, `curl`, about 1 GiB of free space, and a checkout of this epic. Run all blocks in one shell, from the top of the source tree.

## 1. A site with its data elsewhere

```sh
D=$(mktemp -d /tmp/gonn-demo.XXXX)
make build && mkdir $D/etc $D/news
export GONN_SITE=$D/etc/site
./gonn init --storage $D/news/gonn
ls $GONN_SITE $D/news/gonn
grep '^  storage:' $GONN_SITE/site.yaml
```

The site directory has `nnrp`, `peers`, `site.yaml` and `tls`, and no `storage`. The other one has `default.cycbuff`. `site.yaml` names it with its full path.

## 2. What `init` refuses

Each line prints an error, and nothing is made:

```sh
./gonn init --storage $D/news/gonn
./gonn init --site $D/two --storage $D/news/gonn
./gonn init --site $D/two --storage $D/missing/gonn
./gonn init --site $D/two --storage ""
ls $D
```

The errors: `site already initialized`, `is not empty`, `its filesystem may not be mounted`, and `--storage needs a path`. `ls` shows only `etc` and `news`.

## 3. A queue and a reader's database

```sh
sed -E 's/127\.0\.0\.1:[0-9]+/127.0.0.1:0/' $GONN_SITE/site.yaml > $D/site.yaml && cat $D/site.yaml > $GONN_SITE/site.yaml
serve() { ./gonn serve > $D/log 2>&1 & until grep -q 'gonn ready' $D/log; do sleep 0.1; done; }
halt() { kill %% && wait %%; }
serve
./gonn config set path-identity demo.example.net
for key in reader.enabled web.readers web.enabled; do ./gonn config set $key true; done
./gonn group add local.demo
echo secret | ./gonn reader add alice --groups 'local.*' --password-file -
echo secret | ./gonn peer outbound set down 127.0.0.1:9 me --password-file -
./gonn peer subscription limit down '*' && ./gonn peer subscription request down '*'
web=$(./gonn stats | sed -n 's/^management HTTPS: //p')
curl -sk -o /dev/null -w '%{http_code}\n' -H 'Content-Type: application/json' \
    -d '{"username":"alice","password":"secret"}' https://$web/readers/api/v1/session
news=$(./gonn stats | sed -n 's/^reader implicit TLS: //p')
printf '%s\r\n' 'AUTHINFO USER alice' 'AUTHINFO PASS secret' POST > $D/login
printf '%s\r\n' 'From: Alice <alice@example.net>' 'Newsgroups: local.demo' 'Subject: Demo' '' 'Hello.' . > $D/post
(cat $D/login; sleep 1; cat $D/post; sleep 1; printf 'QUIT\r\n') | openssl s_client -quiet -connect $news 2>/dev/null
./gonn peer status down | grep 'outbound queue'
find $D/etc $D/news -name '*.sqlite'
```

The web login prints `200`, the post `240`, and the peer has `1 waiting`. The databases are `metadata.sqlite`, `queues/down.sqlite` and `users/<account-id>.sqlite`, all below `news/gonn`.

## 4. A queue without a peer

Delete the peer by hand, and start again:

```sh
halt; mv $GONN_SITE/peers/down $D/aside; serve
grep 'without a peer' $D/log
```

One warning names `queues/down.sqlite`. Bring the peer back, and its queue is used again:

```sh
mv $D/aside $GONN_SITE/peers/down; ./gonn reload
./gonn peer status down | grep 'outbound queue'
```

Still `1 waiting`. But a **new** peer of that name starts with nothing:

```sh
halt; rm -r $GONN_SITE/peers/down; serve
echo secret | ./gonn peer outbound set down 127.0.0.1:9 me --password-file -
./gonn peer status down | grep 'outbound queue'; grep 'left by an earlier peer' $D/log
```

`0 waiting`, and a line in the log says that the old queue was deleted.

## 5. A backup of the settings while gonn runs

```sh
tar --create --file $D/settings.tar --exclude=control.sock -C $D/etc site
tar --list --file $D/settings.tar | grep -cE 'sqlite|cycbuff|pebble'
```

Prints `0`: no data is among the settings.

## Cleanup

```sh
halt; rm -r $D; unset GONN_SITE
```

## Run

On 2026-12-17 on macOS, from `27a3030` with the fixes of the code review: every block as printed, with the results described. The container was tried on the Mac and on Linux with XFS, see the [report of T-04](reports/T-04.md).
