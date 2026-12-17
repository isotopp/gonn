#!/usr/bin/env python3
"""Look after the groups that sites with gonn send you.

    gonn-feed.py feeds.ini show             the limit, your request, the groups
    gonn-feed.py feeds.ini show --request   only your request, to keep in a file
    gonn-feed.py feeds.ini set PATTERNS     replace the request; '' stops the feed
    gonn-feed.py feeds.ini add PATTERN...   add patterns, and keep the others
    gonn-feed.py feeds.ini remove PATTERN...
    gonn-feed.py feeds.ini apply            make the request what a file says
    gonn-feed.py feeds.ini watch            say what changed since the last time

feeds.ini has a section for each site that sends you news. --feed NAME before
the command chooses one; show, apply and watch otherwise do all of them. File
names count from the directory of feeds.ini.

    [news.example.net]
    address = https://news.example.net:8443/peers/api/v1/downstream.example.com/subscription
    # A file in the format of .netrc, which only you can read. Without it the
    # program asks for the username and the password.
    login = login.netrc
    # Only if the certificate is not from a public authority.
    ca = news.example.net.pem
    # For apply: patterns, one on each line or with commas. # begins a comment.
    request = wanted.txt
    # For watch: a directory to remember the last answer in.
    state = .

Exit status: 0 done, or nothing to do; 3 apply or watch found a difference;
2 something to correct in the call, the files or the patterns; 4 the login, the
address or the certificate is wrong, so do not simply try again; 5 not reachable
or busy, so try again later. Of several feeds, the worst counts: 4, 2, 5, 3, 0.

This is an example to copy and change. It needs Python 3.9 and nothing else.
The guide to it is in the handbook for peers, at /handbooks/peer/client/.
"""

import argparse
import base64
import configparser
import getpass
import http.client
import json
import netrc
import os
import ssl
import sys
import time
import urllib.parse

DONE, MISTAKE, CHANGED, REFUSED, LATER = 0, 2, 3, 4, 5
WORST_FIRST = [REFUSED, MISTAKE, LATER, CHANGED, DONE]

# The server may let a login wait 30 s after failed ones, and then 20 s for a
# free slot, before it answers.
TIMEOUT = 60
# How often to try something, and how long to wait before the next attempt.
ATTEMPTS = 5
LONGEST_WAIT = 60
# ssl.VERIFY_X509_PARTIAL_CHAIN, a name that Python 3.9 does not have yet.
PARTIAL_CHAIN = 0x80000


class Problem(Exception):
    """Ends the work on one feed, with an exit status."""

    def __init__(self, status, text):
        super().__init__(text)
        self.status = status


class AnswerLost(Exception):
    """A request failed on the way. The server may have obeyed it or not."""


# --- Patterns ---------------------------------------------------------------


def split(text):
    """Return the patterns of a list with commas."""
    return [pattern.strip() for pattern in text.split(",")] if text.strip() else []


def add(current, patterns):
    """Add patterns. Each takes the place of its opposite, such as !sci.* of
    sci.*, since the exclusion would win over the pattern."""
    for pattern in patterns:
        opposite = pattern[1:] if pattern.startswith("!") else "!" + pattern
        current = [p for p in current if p != opposite]
        if pattern not in current:
            current.append(pattern)
    return current


def remove(current, patterns):
    return [p for p in current if p not in patterns]


def selects(pattern, group):
    if pattern == "*":
        return True
    if pattern.endswith(".*"):
        return group.startswith(pattern[:-1])
    return group == pattern


# --- Talking to the server --------------------------------------------------


class Feed:
    def __init__(self, name, settings, directory):
        self.name = name
        self.settings = settings
        self.directory = directory
        self.address = urllib.parse.urlsplit(settings.get("address", ""))
        if self.address.scheme != "https" or not self.address.hostname:
            raise Problem(MISTAKE, "address must begin with https://")
        # Checks the certificate and the name in it. Never switch that off:
        # whoever pretends to be the server would get the password.
        try:
            self.tls = ssl.create_default_context(cafile=self.file("ca"))
            if self.file("ca"):
                # Trust the site's own certificate too, not only an authority's.
                self.tls.verify_flags |= PARTIAL_CHAIN
        except OSError as error:
            raise Problem(MISTAKE, f"ca: {error}") from None
        self.authorization = self.basic(*self.login())

    def file(self, setting):
        """Return the path in a setting, or None."""
        name = self.settings.get(setting)
        return os.path.join(self.directory, os.path.expanduser(name)) if name else None

    def login(self):
        """Return the username and the password."""
        path = self.file("login")
        if path:
            try:
                if os.stat(path).st_mode & 0o077:
                    raise Problem(MISTAKE, f"{path}: others can read it; use chmod 600")
                entry = netrc.netrc(path).authenticators(self.address.hostname)
            except (OSError, netrc.NetrcParseError) as error:
                raise Problem(MISTAKE, f"login: {error}") from None
            if not entry:
                raise Problem(MISTAKE, f"{path}: no line for machine {self.address.hostname}")
            return entry[0], entry[2]
        if not sys.stdin.isatty():
            raise Problem(MISTAKE, "no login file, and nobody to ask for the password")
        username = input(f"Username for {self.name}: ")
        return username, getpass.getpass()

    @staticmethod
    def basic(username, password):
        return "Basic " + base64.b64encode(f"{username}:{password}".encode()).decode()

    def send(self, method, body=None, headers=None):
        """Send one request, and return status, headers and text."""
        connection = http.client.HTTPSConnection(
            self.address.hostname, self.address.port, timeout=TIMEOUT, context=self.tls
        )
        try:
            connection.request(
                method,
                self.address.path,
                body=body,
                headers={"Authorization": self.authorization, **(headers or {})},
            )
            response = connection.getresponse()
            return response.status, response.headers, response.read().decode(errors="replace")
        except ssl.SSLCertVerificationError as error:
            raise Problem(REFUSED, f"the certificate is not trusted: {error.verify_message}") from None
        except (OSError, http.client.HTTPException) as error:
            raise AnswerLost(str(error) or type(error).__name__) from None
        finally:
            connection.close()

    def call(self, method, body=None, headers=None):
        """Send a request until the server has time for it. Return headers and
        the view of the subscription, or None if it has changed (412)."""
        for _ in range(ATTEMPTS):
            status, answer, text = self.send(method, body, headers)
            if status == 200:
                try:
                    return answer, json.loads(text)
                except ValueError:
                    raise Problem(LATER, "the answer is not from gonn") from None
            if status == 412:
                return answer, None
            text = f"{status} {text.strip()}"
            if status in (429, 503):
                # Neither has looked at the request, so it can be sent again.
                wait = seconds(answer.get("Retry-After"))
                if wait > LONGEST_WAIT:
                    raise Problem(LATER, f"{text}: try again in {wait} seconds")
                time.sleep(wait)
            elif status in (401, 403, 404):
                # Never repeat these: failed logins lock the address out.
                raise Problem(REFUSED, text)
            elif 400 <= status < 500:
                raise Problem(MISTAKE, text)
            elif status >= 500:
                raise Problem(LATER, text)
            else:
                # Such as a redirect, which could lead the login elsewhere.
                raise Problem(REFUSED, text)
        raise Problem(LATER, text)

    def read(self):
        """Return the subscription, and the tag that a change has to name."""
        try:
            headers, view = self.call("GET")
        except AnswerLost as error:
            raise Problem(LATER, f"not reachable: {error}") from None
        return view, headers["ETag"]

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


def seconds(retry_after):
    """Return how long to wait. The server sends a number."""
    return int(retry_after) if retry_after and retry_after.isdigit() else 1


# --- Commands ---------------------------------------------------------------


def show(feed, arguments):
    view, _ = feed.read()
    if arguments.request:
        print(view["requested"])
        return DONE
    print(f"{feed.name}\n  limit:   {view['allowed']}\n  request: {view['requested']}")
    for group in view["effectiveGroups"]:
        print(f"    {group}")
    return DONE


def save(feed, edit):
    view, changed = feed.change(edit)
    if changed:
        print(f"{feed.name}: saved {view['requested'] or 'an empty request'}")
        for pattern in split(view["requested"]):
            if pattern.startswith("!"):
                continue
            if not any(selects(pattern, group) for group in view["effectiveGroups"]):
                print(f"{feed.name}: {pattern} selects nothing that the site carries and the limit allows")
    return changed


def edit_request(feed, arguments):
    """Do set, add or remove."""
    patterns = split(",".join(arguments.patterns))
    edits = {
        "set": lambda current: patterns,
        "add": lambda current: add(current, patterns),
        "remove": lambda current: remove(current, patterns),
    }
    if not save(feed, edits[arguments.command]):
        print(f"{feed.name}: nothing to do")
        if arguments.command == "remove":
            print("None of these is in the request. To leave out a group that another pattern selects, add it with a ! before it.")
    return DONE


def apply(feed, arguments):
    path = feed.file("request")
    if not path:
        raise Problem(MISTAKE, "no request file in the settings")
    try:
        with open(path, encoding="utf-8") as file:
            lines = [line.split("#")[0].strip().strip(",") for line in file]
    except OSError as error:
        raise Problem(MISTAKE, f"request: {error}") from None
    wanted = split(",".join(line for line in lines if line))
    if not wanted:
        # More likely an accident than a wish.
        raise Problem(MISTAKE, f"{path} is empty; to stop the feed, use: set ''")
    return CHANGED if save(feed, lambda current: wanted) else DONE


def watch(feed, arguments):
    directory = feed.file("state")
    if not directory:
        raise Problem(MISTAKE, "no state directory in the settings")
    path = os.path.join(directory, feed.name + ".json")
    view, _ = feed.read()
    try:
        with open(path, encoding="utf-8") as file:
            before = json.load(file)
    except FileNotFoundError:
        before = view  # The first time there is nothing to compare with.
    except (OSError, ValueError) as error:
        raise Problem(MISTAKE, f"{path}: {error}") from None

    news = []
    if view["allowed"] != before["allowed"]:
        news.append(f"the limit was {before['allowed']} and is {view['allowed']}")
    old, new = set(before["effectiveGroups"]), set(view["effectiveGroups"])
    news += [f"new group {group}" for group in sorted(new - old)]
    news += [f"group gone: {group}" for group in sorted(old - new)]
    for line in news:
        print(f"{feed.name}: {line}")

    # Replace the file in one step, so that it is never half written.
    try:
        with open(path + ".new", "w", encoding="utf-8") as file:
            json.dump(view, file)
        os.replace(path + ".new", path)
    except OSError as error:
        raise Problem(MISTAKE, f"state: {error}") from None
    return CHANGED if news else DONE


def main():
    parser = argparse.ArgumentParser(
        description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter
    )
    parser.add_argument("settings", metavar="feeds.ini")
    parser.add_argument("--feed", metavar="NAME", help="only this section of feeds.ini")
    commands = parser.add_subparsers(dest="command", required=True)
    command = commands.add_parser("show")
    command.add_argument("--request", action="store_true", help="print only the request")
    command.set_defaults(run=show)
    for name in ("set", "add", "remove"):
        command = commands.add_parser(name)
        command.add_argument("patterns", nargs="+", metavar="PATTERN")
        command.set_defaults(run=edit_request)
    commands.add_parser("apply").set_defaults(run=apply)
    commands.add_parser("watch").set_defaults(run=watch)
    arguments = parser.parse_args()

    settings = configparser.ConfigParser(interpolation=None)
    try:
        with open(arguments.settings, encoding="utf-8") as file:
            settings.read_file(file)
    except (OSError, configparser.Error) as error:
        parser.error(str(error))
    names = [arguments.feed] if arguments.feed else settings.sections()
    if not names or not all(settings.has_section(name) for name in names):
        parser.error(f"no such feed in {arguments.settings}")
    if arguments.run is edit_request and len(names) > 1:
        parser.error("choose the feed to change with --feed")

    # Keeps errors in their place when the output goes to a file or a mail.
    sys.stdout.reconfigure(line_buffering=True)
    results = []
    for name in names:
        try:
            feed = Feed(name, settings[name], os.path.dirname(arguments.settings))
            results.append(arguments.run(feed, arguments))
        except Problem as problem:
            # The other feeds still get their turn.
            print(f"{name}: {problem}", file=sys.stderr)
            results.append(problem.status)
    return min(results, key=WORST_FIRST.index)


if __name__ == "__main__":
    sys.exit(main())
