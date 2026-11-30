"""Run the stock INN relay after verified REST and Chromium subscription edits."""
import base64
import contextlib
import hashlib
import json
import ssl
import subprocess
import urllib.error
import urllib.request

from run import (
    GONN_TLS_PORT, INN_PORT, INSTALL, NNTP, SITE, article,
    daemon, gonn, retained_ids, run, wait_for, waiting,
)

PEER = "inn.example.test"
USERNAME = "fixture-subscription"
PASSWORD = "fixture-management-password"
API = "/api/v1/peers/" + PEER + "/subscription"
MANAGEMENT_URL = "https://127.0.0.1:8443"
WEBDRIVER_URL = "http://127.0.0.1:9515"
CERT = SITE / "tls/cert.pem"
ALLOWED = "local.one,local.two"


def api(method="GET", requested=None, validator=None):
    authorization = base64.b64encode(f"{USERNAME}:{PASSWORD}".encode()).decode()
    headers = {"Authorization": "Basic " + authorization}
    body = None
    if requested is not None:
        headers.update({"If-Match": validator, "Content-Type": "application/json"})
        body = json.dumps({"requested": requested}).encode()
    request = urllib.request.Request(MANAGEMENT_URL + API, body, headers, method=method)
    context = ssl.create_default_context(cafile=CERT)
    with urllib.request.urlopen(request, context=context, timeout=10) as response:
        assert response.status == 200, response.status
        etag = response.headers["ETag"]
        assert etag and etag.startswith('"') and etag.endswith('"'), etag
        return json.load(response), etag


def assert_subscription(view, requested, effective_group):
    assert view == {
        "allowed": ALLOWED,
        "requested": requested,
        "effective": {"allowed": ALLOWED, "requested": requested},
        "effectiveGroups": [effective_group],
    }, view


def edit_rest(requested):
    current, validator = api()
    assert_subscription(current, "local.one", "local.one")
    saved, updated = api("PUT", requested, validator)
    assert_subscription(saved, requested, "local.two")
    assert validator != updated
    print("Direct HTTPS GET/PUT preserved the denied request and returned a new strong ETag.")


def webdriver(path, method="GET", payload=None):
    body = None if payload is None else json.dumps(payload).encode()
    request = urllib.request.Request(WEBDRIVER_URL + path, body, {
        "Content-Type": "application/json",
    }, method=method)
    with urllib.request.urlopen(request, timeout=10) as response:
        return json.load(response)["value"]


def public_key_hash():
    pem = run("openssl", "x509", "-in", str(CERT), "-pubkey", "-noout")
    der = subprocess.run(
        ["openssl", "pkey", "-pubin", "-outform", "DER"],
        input=pem.encode(), capture_output=True, timeout=5, check=True,
    ).stdout
    return base64.b64encode(hashlib.sha256(der).digest()).decode()


def edit_browser(requested):
    print(run("chromium", "--version").strip())
    with daemon("chromedriver", "chromedriver", "--port=9515"):
        def driver_ready():
            try:
                return webdriver("/status")["ready"]
            except urllib.error.URLError:
                return False

        wait_for("ChromeDriver", driver_ready)
        options = {
            "browserName": "chrome",
            "goog:chromeOptions": {
                "binary": "/usr/bin/chromium",
                "args": [
                    "--headless", "--no-sandbox", "--disable-dev-shm-usage",
                    "--disable-background-networking", "--no-first-run",
                    "--ignore-certificate-errors-spki-list=" + public_key_hash(),
                ],
            },
        }
        session = webdriver("/session", "POST", {"capabilities": {"alwaysMatch": options}})
        endpoint = "/session/" + session["sessionId"]

        def evaluate(script, *args):
            return webdriver(endpoint + "/execute/sync", "POST", {"script": script, "args": args})

        def set_value(selector, value):
            evaluate("document.querySelector(arguments[0]).value = arguments[1]", selector, value)

        def click(selector):
            evaluate("document.querySelector(arguments[0]).click()", selector)

        def selected_groups():
            return evaluate("return Array.from(document.querySelectorAll('#effective-groups li'), item => item.textContent)")

        try:
            webdriver(endpoint + "/url", "POST", {"url": MANAGEMENT_URL})
            wait_for("embedded Chromium login",
                     lambda: evaluate("return document.querySelector('#sign-in') !== null"))
            for selector, value in (("#peer", PEER), ("#username", USERNAME), ("#password", PASSWORD)):
                set_value(selector, value)
            click("#sign-in")
            wait_for("Chromium loads REST-edited subscription",
                     lambda: evaluate("return document.querySelector('#requested').value")
                     == "local.two,local.blocked")
            assert selected_groups() == ["local.two"]
            set_value("#requested", requested)
            click("#save-subscription")
            wait_for("Chromium confirms save",
                     lambda: evaluate("return document.querySelector('#editor-status').textContent")
                     == "Subscription saved.")
            saved, _ = api()
            assert_subscription(saved, requested, "local.one")
            assert selected_groups() == ["local.one"]
        finally:
            with contextlib.suppress(urllib.error.URLError):
                webdriver(endpoint, "DELETE")
    print("Chromium saved through the embedded editor, and direct HTTPS observed the persisted request.")


def exchange_after_edit(downstream, reverse, phase, old, new, edit):
    gonn("peer", "pause", PEER, "outbound")
    with NNTP(GONN_TLS_PORT, cert=CERT) as sender:
        sender.auth("fixture-injector", "fixture-inject-gonn")

        def offer(name, groups):
            message_id = f"<{phase}-{name}@checkpoint.example.test>"
            sender.offer(message_id, article(message_id, groups, "fixture-origin!not-for-mail"))
            return message_id

        previously_queued = offer("fixed", old)
        assert waiting(PEER) == 1
        edit(new + ",local.blocked")
        assert waiting(PEER) == 1
        previous_pattern = offer("old-pattern", old)
        denied = offer("denied", "local.blocked")
        # The only allowed/requested group comes after the 512-byte K/V cache.
        groups = ",".join(["local.blocked", *(f"local.padding{i:02d}" for i in range(44)), new])
        assert groups.index(new) > 512, groups
        crosspost = offer("crosspost", groups)
        assert waiting(PEER) == 2
        gonn("peer", "resume", PEER, "outbound")
        for message_id in (crosspost, previously_queued):
            wait_for(f"stock INN receipt of {message_id}", lambda: downstream.accepted(message_id))
        wait_for("healthy INN queue drain", lambda: "outbound queue: 0 waiting\noutbound in flight: 0"
                 in gonn("peer", "status", PEER))
        retained = set(retained_ids())
        for message_id in (previous_pattern, denied):
            assert message_id in retained
            assert not downstream.offered(message_id), message_id
        assert b"Newsgroups: " + groups.encode() + b"\r\n" in downstream.received(crosspost)

    reverse_id = f"<{phase}-reverse@checkpoint.example.test>"
    with NNTP(INN_PORT, source="127.0.0.2") as origin:
        origin.auth("fixture-injector", "fixture-inject-inn")
        origin.offer(reverse_id, article(reverse_id, new, "reverse-origin!not-for-mail"))
    wait_for("reverse stock INN relay after subscription edit", lambda: reverse.accepted(reverse_id))
    wait_for("reverse release article is retained", lambda: reverse_id in retained_ids())
    print(f"{phase}: stock INN accepted the already queued ID and the new crosspost. "
          f"Gonn kept the old-only and admin-denied arrivals local and accepted the reverse relay.")


def checkpoint_release(downstream, reverse):
    assert {child.name for child in INSTALL.iterdir()} == {"gonn", "site"}
    print("Clean install directory contains only the Linux gonn executable and its runtime site.")
    gonn("peer", "subscription", "limit", PEER, ALLOWED)
    gonn("peer", "subscription", "request", PEER, "local.one")
    gonn("peer", "user", "add", PEER, USERNAME, "--password-file", "-", secret=PASSWORD)
    gonn("operator", "config", "set", "management.address", "127.0.0.1:8443")
    gonn("operator", "config", "set", "management.enabled", "true")
    exchange_after_edit(downstream, reverse, "rest", "local.one", "local.two", edit_rest)
    exchange_after_edit(downstream, reverse, "browser", "local.two", "local.one", edit_browser)
