# Client guide

What the [app](../03-using-the-app.md) does, a program can do too, through the peers' interface. This guide is for those who write such a program, or want to use the finished [example](#the-example-program). It shows each task with `curl`, where that is enough, and with Python.

With the interface you can read your limit, your request, and the groups that come of them, and you can change your request. You can also read [how the feed is doing](04-reading-the-statistics.md). You cannot change the limit, or see other peers. [How your feed is chosen](../01-how-your-feed-is-chosen.md) has the terms.

There is one address for the subscription, in which the last part but one is your peer name:

```text
https://news.example.net:8443/peers/api/v1/downstream.example.com/subscription
```

`GET` reads, and `PUT` saves. The [reference](../../reference/management-api.md#get-peersapiv1peersubscription) lists each field and status. This guide says how to use them.

| You want to | Read |
|---|---|
| Get a first answer | This page |
| Change your request without undoing what others did | [Changing the request](01-changing-the-request.md) |
| Let a timer do it, for one site or several | [Running unattended](02-running-unattended.md) |
| Know when to try again and when to stop | [Errors](03-errors.md) |
| Read how many articles wait for you, and other numbers | [Reading the statistics](04-reading-the-statistics.md) |

## Prepare

Ask the operator for a [management login](../README.md#what-you-need) for programs. Then make a directory for your files:

```sh
mkdir -m 700 gonn-feed
cd gonn-feed
```

**Keep the login in a file.** On a command line, others on the machine can see it, and the shell remembers it. Open an empty file that only you can read:

```sh
touch login.netrc
chmod 600 login.netrc
```

Write this line into it with an editor, with the name of the server, your username and your password:

```text
machine news.example.net login downstream-admin password <password>
```

This is the format of `.netrc`, which `curl` and Python both read. The name of the server is there without `https://` and without the port. A password with spaces, quotes or a backslash in it makes trouble here. Ask for another.

**If the certificate of the site is self-signed,** ask the operator for the file `cert.pem`, and save it as `news.example.net.pem`. You can also fetch it yourself:

```sh
openssl s_client -connect news.example.net:8443 -servername news.example.net </dev/null |
    openssl x509 >news.example.net.pem
openssl x509 -in news.example.net.pem -noout -fingerprint -sha256
```

Then compare the fingerprint with the operator, on the telephone for example: nothing else tells you that the certificate is the right one. **Never switch the check off**, with `curl -k` or its like in other programs. Whoever pretends to be the site would get your password.

With a certificate from a public authority you need no such file. Leave out `--cacert`, `cafile` and `ca` in all examples.

## The first call

With `curl`:

```sh
curl --netrc-file login.netrc --cacert news.example.net.pem \
    https://news.example.net:8443/peers/api/v1/downstream.example.com/subscription
```

The answer is one line. Here it has more, to be easier to read:

```json
{
  "allowed": "comp.*,sci.*,!comp.binaries.*",
  "requested": "comp.lang.*",
  "effective": {
    "allowed": "comp.*,sci.*,!comp.binaries.*",
    "requested": "comp.lang.*"
  },
  "effectiveGroups": ["comp.lang.c", "comp.lang.go", "comp.lang.python"]
}
```

`allowed` is the limit, `requested` your request, and `effectiveGroups` the groups that result.

With Python, which needs nothing but its standard library:

```sh
python3 - <<'EOF'
import base64, http.client, json, netrc, ssl

host = "news.example.net"
username, _, password = netrc.netrc("login.netrc").authenticators(host)
login = base64.b64encode(f"{username}:{password}".encode()).decode()

tls = ssl.create_default_context(cafile="news.example.net.pem")
tls.verify_flags |= 0x80000  # trust the site's own certificate

server = http.client.HTTPSConnection(host, 8443, timeout=60, context=tls)
server.request(
    "GET",
    "/peers/api/v1/downstream.example.com/subscription",
    headers={"Authorization": f"Basic {login}"},
)
answer = server.getresponse()
text = answer.read().decode()
print(answer.status, answer.headers["ETag"])
if answer.status == 200:
    print("\n".join(json.loads(text)["effectiveGroups"]))
else:
    print(text)
EOF
```

It prints the status, the tag that you need [to change something](01-changing-the-request.md), and the groups:

```text
200 "8f0c…e41b"
comp.lang.c
comp.lang.go
comp.lang.python
```

If you get `401` instead, do not repeat the call until you have found the reason: [failed logins lock your address out](03-errors.md#never-repeat-a-401).

## The example program

[`gonn-feed.py`](../examples/gonn-feed.py) does all that this guide describes. It is one file for Python 3.9 or newer, and needs no other package. Copy it, use it as it is, or take from it what you need. It is an example and not a product: nobody promises further versions.

Fetch it from the site itself, where it needs no login, and look at what you got:

```sh
curl --cacert news.example.net.pem -O https://news.example.net:8443/handbooks/peer/examples/gonn-feed.py
python3 gonn-feed.py --help
```

It reads its settings from a file. Save this as `feeds.ini`, beside the login and the certificate:

```ini
[news.example.net]
address = https://news.example.net:8443/peers/api/v1/downstream.example.com/subscription
login = login.netrc
ca = news.example.net.pem
```

Then look at your feed:

```console
$ python3 gonn-feed.py feeds.ini show
news.example.net
  limit:   comp.*,sci.*,!comp.binaries.*
  request: comp.lang.*
    comp.lang.c
    comp.lang.go
    comp.lang.python
```

## What you can rely on

The `v1` in the address is the version of the interface. [What works in `v1` goes on working](../../reference/management-api.md#versions-of-the-interface): only additions come to it, and a change of any other kind gets a new version with an address of its own. In return, your program has to:

- **ignore fields in an answer that it does not know,** since more may come;
- **send `requested` and no other field,** since the server refuses what it does not know;
- **use the address as it is, with its version,** and not look for a newer one by itself;
- **decide by the status and never by the text of an error,** which is for people.
