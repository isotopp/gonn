# Changing the request

A `PUT` replaces the whole request. There is no call that adds a single group. So every change has three steps: read the request, change the text, write it back.

Between reading and writing, somebody else can save: a colleague in the app, another program, or the operator. If you then wrote your text back, their change would be lost without a word. Therefore each answer has an `ETag`, a tag that stands for exactly this state. You send it back in `If-Match`, and the server saves only if the state is still the same. Otherwise it answers `412` and changes nothing. Without `If-Match` it answers `428`.

## Replace the request

With `curl`, first read, and keep the tag in a file:

```sh
curl --netrc-file login.netrc --cacert news.example.net.pem --etag-save etag.txt \
    https://news.example.net:8443/peers/api/v1/downstream.example.com/subscription
```

Then write. Single quotes keep the shell away from `*` and `!`:

```sh
curl --netrc-file login.netrc --cacert news.example.net.pem \
    --request PUT --header "If-Match: $(cat etag.txt)" \
    --header 'Content-Type: application/json' \
    --data '{"requested":"comp.lang.*,sci.math"}' \
    https://news.example.net:8443/peers/api/v1/downstream.example.com/subscription
```

The answer is the new state, as if you had read it again, with a new tag. For the next change, read again.

With the [example program](README.md#the-example-program) it is one command, which does both steps:

```sh
python3 gonn-feed.py feeds.ini set 'comp.lang.*,sci.math'
```

## Add or remove a pattern

The program reads the request, changes the list, and writes it back, so that the other patterns stay:

```console
$ python3 gonn-feed.py feeds.ini add sci.physics alt.test
news.example.net: saved comp.lang.*,sci.math,sci.physics,alt.test
news.example.net: alt.test selects nothing that the site carries and the limit allows
$ python3 gonn-feed.py feeds.ini remove alt.test
news.example.net: saved comp.lang.*,sci.math,sci.physics
```

To leave out one group that a pattern selects, add an exclusion. `remove comp.lang.c` would do nothing, since the list has `comp.lang.*` and not that group:

```sh
python3 gonn-feed.py feeds.ini add '!comp.lang.c'
```

If you write this yourself, mind two things about [patterns](../02-patterns.md):

- **An exclusion wins over the same pattern without `!`.** Adding `sci.math` to a list with `!sci.math` changes nothing. So the program puts the one in the place of the other.
- **An empty place between commas is an error.** Work with a list and join it at the end, instead of cutting up the text. An empty list is allowed, and stops the feed.

```python
for pattern in patterns:
    opposite = pattern[1:] if pattern.startswith("!") else "!" + pattern
    current = [p for p in current if p != opposite]
    if pattern not in current:
        current.append(pattern)
```

## After `412`, repeat the change and not the text

`412` means that what you read is no longer true. Read again, and make *the same change* to what is there now. If you send your old text with the new tag instead, you undo what the other one did, which is what `If-Match` is there to prevent.

`412` can come although nobody touched your request. When the operator changes your limit, or adds or removes a group that your lists select, the answer changes, and so does its tag.

In the program, `edit` is a function that changes a list, such as "add these patterns". It is used again on each attempt:

```python
def change(self, edit):
    """Let edit change the list of patterns, and save it. Return the view
    after it, and whether anything was saved."""
    sent = False
    for _ in range(ATTEMPTS):
        view, tag = self.read()
        current = split(view["requested"])
        wanted = edit(current)
        if set(wanted) == set(current):
            # Nothing to do, or an earlier attempt was saved after all.
            return view, sent
        try:
            _, saved = self.call(
                "PUT",
                json.dumps({"requested": ",".join(wanted)}),
                {"If-Match": tag, "Content-Type": "application/json"},
            )
        except AnswerLost:
            sent = True
            continue  # Was it saved? Look, before sending it again.
        if saved:
            return saved, True
        # Somebody saved first. Make the same change to what is there now.
    raise Problem(LATER, f"gave up after {ATTEMPTS} attempts to save")
```

It gives up after five attempts. More than one or two are a sign that two programs fight over the request.

## When the answer gets lost

If the connection breaks after a `PUT`, you do not know whether the server saved. Do not send it again at once. Read, and compare: if the request is what you wanted, all is well. The function above does that by itself. After `AnswerLost` it begins again, and if its change is already there, nothing is left to do.

## Look at what came of it

A request is saved even if it selects nothing: a group may be outside the limit, or not carried, or its name misspelt. So compare the answer with what you asked for. The program names each pattern that fits none of the `effectiveGroups`:

```python
for pattern in split(view["requested"]):
    if pattern.startswith("!"):
        continue
    if not any(selects(pattern, group) for group in view["effectiveGroups"]):
        print(f"{feed.name}: {pattern} selects nothing that the site carries and the limit allows")
```

This is no error. The pattern can stay, and works as soon as the limit and the groups of the site permit.

## Stop the feed for now

An empty request stops the feed and keeps the peering. Articles that reach the site meanwhile [do not come later](../03-using-the-app.md#change-your-request).

Keep your request in a file first:

```sh
python3 gonn-feed.py feeds.ini show --request >before.txt
python3 gonn-feed.py feeds.ini set ''
```

To take the feed up again with the same request:

```sh
python3 gonn-feed.py feeds.ini set "$(cat before.txt)"
```

With `curl`, add `--output before.json` to the call that reads, and send `{"requested":""}` in the one that writes. Later, read again for a new tag, and send the old value of `requested`.
