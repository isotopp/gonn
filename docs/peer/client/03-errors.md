# Errors

Decide by the status. The text that comes with it is for people: show it or log it, but do not look for words in it. The [reference](../../reference/management-api.md#status-codes) has the causes.

| Status | What your program does |
|---|---|
| `400`, `413`, `415`, `428` | **Correct the request.** The same one will fail again. `400` for a pattern comes with a text that names it. |
| `401`, `403`, `404` | **Stop, and tell a person.** The login, the peer name or the address is wrong, or the operator has switched the interface off. |
| `412` | **Read again,** and [make the same change](01-changing-the-request.md#after-412-repeat-the-change-and-not-the-text) to what you get. |
| `429`, `503` | **Wait** as long as `Retry-After` says, if that is short. Otherwise leave it to the next run. |
| `500`, no connection | **Try later.** After a `PUT`, [look whether it was saved](01-changing-the-request.md#when-the-answer-gets-lost). |
| Anything else | Stop, and tell a person. |

`curl` takes an answer with an error for a success, and ends with status 0. In a script, add `--fail-with-body`: then it still prints the text, and ends with 22. `--write-out '%{http_code}'` prints the status.

Do not follow a redirect. The interface has none, and following one could give your login to another server.

## Never repeat a `401`

A login that was refused once will be refused again, and each attempt counts. After a few failures the server lets every login from your address wait, and if they were for several usernames, it then [locks the address out](../04-when-something-does-not-work.md#failed-logins-and-the-lockout): also the app, other programs, and your news server if it logs in there. So after `401` a program stops, and a person looks at the login.

Mind helpers that repeat by themselves, such as a loop in the shell around `curl`, or a service with `Restart=on-failure`.

## Wait as long as you are told

`429` and `503` can have a `Retry-After` with a number of seconds. `503` comes when too many logins arrive at once, and a second is enough. `429` comes during a lockout, with the whole length of it, 900 seconds by default. Then it is better to end, and leave the rest to the next run.

If there is no such header, wait a second. Give up after a few attempts in any case. With both statuses the server has changed nothing, so you can send a `PUT` again as it was:

```python
if status in (429, 503):
    # Neither has looked at the request, so it can be sent again.
    wait = seconds(answer.get("Retry-After"))
    if wait > LONGEST_WAIT:
        raise Problem(LATER, f"{text}: try again in {wait} seconds")
    time.sleep(wait)
elif status in (401, 403, 404):
    # Never repeat these: failed logins lock the address out.
    raise Problem(REFUSED, text)
```

## Be patient with a login

An answer usually comes in a fraction of a second. It can take much longer and still be right: after failed logins from your address the server waits up to 30 seconds before it looks at the next one, and then up to 20 for a free slot if it is busy. If you send several requests at once after such failures, they wait for each other, up to 50 seconds more. Together that is 100 seconds. So **wait two minutes before you give up.** A program that gives up after ten seconds and tries again never gets in. With `curl`, that is `--max-time 120`.

The operator can change these times ([login failures](../../reference/environment.md#login-failures), [`web.login-wait`](../../reference/site-yaml.md)).
