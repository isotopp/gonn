# Your news feed from \<site name>

*Operator: fill in the values in angle brackets and send this to a downstream peer together with a management login (sent separately). See [chapter 9 of the handbook](../../handbook/09-subscriptions.md).*

---

`<site name>` sends your site Usenet articles. You can see which groups you receive, and change them, yourself: in a web page, or with an HTTPS API for scripts.

| | |
|---|---|
| Web page | `https://<host>:<port>/peers/` |
| API address | `https://<host>:<port>/peers/api/v1/<your peer name>/subscription` |
| Your peer name | `<your peer name>` |
| Username | `<username>` (the password is sent separately) |
| Contact | `<name, email>` |

You can also sign in with the username and password your site uses to feed us, if it does.

## How your feed is chosen

Two lists of group patterns decide what we send you:

- **Our limit**: the groups we are willing to send you. Only we can change it.
- **Your request**: the groups you want. You can change it.

You receive an article when at least one of its newsgroups is in both. A crossposted article arrives with its full list of newsgroups, including groups you did not ask for.

Your request can include groups outside our limit. They have no effect until we widen the limit, and then they start arriving without you asking again. If you need more than the limit allows, write to the contact above.

**Changes affect new articles only.** Articles that arrived at our site before your change are sent, or not sent, under the old setting. We do not resend older articles when you add a group.

## Pattern syntax

Patterns are separated by commas.

| Pattern | Selects |
|---|---|
| `comp.lang.go` | that one group |
| `comp.*` | every group below `comp`, but not a group called just `comp` |
| `*` | every group |
| `!comp.binaries.*` | excludes the groups below `comp.binaries` |

The most specific pattern wins, counted in name components. When an inclusion and an exclusion are equally specific, the exclusion wins. So `comp.*,!comp.binaries.*,comp.binaries.misc` selects the groups below `comp` without those below `comp.binaries`, except `comp.binaries.misc`.

Other wildcards, such as `comp*` or `*.binaries.*`, are not valid. An empty request selects nothing and stops your feed.

## Using the web page

1. Open the web page and sign in with the peer name, username, and password.
2. The page shows **Requested groups** (yours, editable), the **Local operator limit** (ours), and the **Effective subscription**: the groups we carry that match both.
3. Edit the requested groups and choose **Save subscription**.

If the subscription changes while you are editing (because we changed the limit, or a colleague saved first), the page keeps your draft and says so. Choose **Reload subscription** to load the current version, then make your change again.

The effective list shows only groups we carry. A crosspost can also bring you groups outside that list.

## Using the API

Use HTTP Basic authentication over HTTPS. Read the current subscription:

```sh
curl -s -u '<username>' -D headers.txt \
    https://<host>:<port>/peers/api/v1/<your peer name>/subscription
```

```json
{"allowed":"comp.*,sci.*","requested":"comp.lang.*","effective":{"allowed":"comp.*,sci.*","requested":"comp.lang.*"},"effectiveGroups":["comp.lang.c","comp.lang.go"]}
```

| Field | Meaning |
|---|---|
| `allowed` | Our limit |
| `requested` | Your request |
| `effective` | The two patterns in force. Normally the same as the two above. |
| `effectiveGroups` | Groups we carry that match both |

The `ETag` header in `headers.txt` identifies this version. To change your request, send it back with `PUT` and the exact ETag in `If-Match`:

```sh
etag=$(awk -F': ' 'tolower($1) == "etag" { print $2 }' headers.txt | tr -d '\r')
curl -s -u '<username>' -X PUT \
    -H "If-Match: $etag" -H 'Content-Type: application/json' \
    -d '{"requested":"comp.lang.*,sci.math"}' \
    https://<host>:<port>/peers/api/v1/<your peer name>/subscription
```

A successful save returns `200`, the new subscription, and a new ETag. Other replies:

| Status | Meaning | What to do |
|---|---|---|
| `400` | The body or a pattern is invalid. The reply says which. | Fix the request. |
| `401` | Wrong username or password. | Check the login. |
| `403` | Your login belongs to another peer name. | Check the peer name in the URL. |
| `412` | The subscription changed since you read it, or the ETag is wrong. | Read it again, then retry. |
| `415` | `Content-Type` is not `application/json`. | Add the header. |
| `428` | No `If-Match` header. | Send the ETag. |
| `429` | Too many failed logins from your address. | Wait the seconds in `Retry-After`, then check the login before you retry. |
| `503` | Too many logins at once. | Retry after a second. |

The body must be a JSON object with only the `requested` field.

## Unsubscribing

- **From one hierarchy**: remove it from your request, or add an exclusion such as `!alt.binaries.*`.
- **From everything, for a while**: save an empty request, `{"requested":""}`, or ask us to pause the feed.
- **For good**: see [Ending a peering](depeering.md).
