"""Run the ordinary posting release gate with tin and stock INN."""
import base64
import contextlib
import email.policy
import errno
import fcntl
import hashlib
import mailbox
import os
import pty
import re
import select
import signal
import struct
import termios
import time
from email import message_from_bytes

from run import (
    GONN_TLS_PORT, INN_PORT, ROOT, SITE, NNTP, article, gonn, inn_retains, news,
    retained_ids, run, wait_for, waiting,
)

READER_PORT = 1563
CERT = SITE / "tls/cert.pem"
POSTER = "fixture-poster"
PASSWORD = "fixture-posting-only"
STOCK = "inn.example.test"
ONE, TWO = "local.one", "local.two"
SINGLE = "<tin-single@checkpoint.example.test>"
CROSS = "<tin-crosspost@checkpoint.example.test>"
UPSTREAM = "<transit-with-posting@checkpoint.example.test>"
REVERSE = "<inn-reverse-with-posting@checkpoint.example.test>"
MIME_TEXT = "A MIME body with café.\n.dot-stuffed text\n"


def configure_reader():
    for group in ("local.three", "local.four", "local.five", "local.six"):
        gonn("operator", "group", "add", group)
    gonn("operator", "group", "add", "local.moderated", "--moderated")
    gonn("user", "add", POSTER, "--groups", "local.*,!local.blocked",
         "--password-file", "-", secret=PASSWORD)
    assert "crosspost-limit: 5" in gonn("operator", "config", "show")
    gonn("operator", "config", "set", "reader.enabled", "true")


def draft(identifier, groups, subject, extra=()):
    return "\n".join((
        "From: Fixture Poster <poster@checkpoint.example.test>", f"Newsgroups: {groups}",
        "Followup-To: local.one", f"Subject: {subject}", f"Message-ID: {identifier}",
        "MIME-Version: 1.0", "Content-Type: text/plain; charset=UTF-8",
        "Content-Transfer-Encoding: quoted-printable", *extra,
        "", "A MIME body with caf=C3=A9.", ".dot-stuffed text", "",
    ))


def tin_posts():
    home = ROOT / "tin-posting"
    config = home / ".tin"
    home.mkdir(mode=0o700)
    config.mkdir()
    (home / "Mail").mkdir()
    (config / "active.mail").touch()
    cancellation_secret = home / ".cancelsecret"
    cancellation_secret.touch(mode=0o600)
    (config / "tinrc").write_text(
        f"tls_ca_cert_file={CERT}\n"
        "inews_prog=--internal\n"
        "mail_address=Fixture Poster <poster@checkpoint.example.test>\n"
    )
    auth = home / ".newsauth"
    auth.write_text(f"127.0.0.1 {PASSWORD} {POSTER}\n")
    auth.chmod(0o600)
    newsrc = home / ".newsrc"
    newsrc.write_text(f"{ONE}:\n{TWO}:\n")
    with contextlib.closing(mailbox.mbox(config / "postponed.articles")) as postponed:
        postponed.add(draft(SINGLE, ONE, "Tin ordinary MIME post"))
        postponed.add(draft(CROSS, f"{ONE},{TWO}", "Tin MIME crosspost"))
    args = ["tin", "-r", "-g", "127.0.0.1", "-p", str(READER_PORT),
            "-A", "-T", "-n", "-f", str(newsrc), "-o", "-D", "NNTP", "-v", "-t", "5"]
    env = {**os.environ, "HOME": str(home), "TIN_HOMEDIR": str(home),
           "TERM": "xterm", "LC_ALL": "C.UTF-8", "TMPDIR": str(home)}
    pid, fd = pty.fork()
    if pid == 0:
        fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", 28, 100, 0, 0))
        os.execvpe("tin", args, env)
    output = bytearray()
    status = None
    try:
        deadline = time.monotonic() + 30
        while time.monotonic() < deadline:
            if select.select([fd], [], [], 0.1)[0]:
                try:
                    output.extend(os.read(fd, 32768))
                except OSError as error:
                    if error.errno != errno.EIO:
                        raise
            finished, result = os.waitpid(pid, os.WNOHANG)
            if finished:
                status = result
                break
    finally:
        if status is None:
            with contextlib.suppress(ProcessLookupError):
                os.kill(pid, signal.SIGKILL)
            os.waitpid(pid, 0)
        os.close(fd)
    screen = re.sub(rb"\x1b(?:\[[0-?]*[ -/]*[@-~]|[()][0-9A-Za-z]|[=>@-_])", b"", output)
    screen = screen.decode(errors="replace").replace(PASSWORD, "[redacted]")
    lines = [line.strip() for line in screen.splitlines() if line.strip()]
    if status != 0:
        print("\n".join(lines))
        path = home / "NNTP"
        if path.exists():
            print(path.read_text(errors="replace").replace(PASSWORD, "[redacted]"))
        raise RuntimeError(f"tin did not finish posting successfully ({status})")
    assert "Authorized for user: " + POSTER in screen
    print("\n".join(line for line in lines
                    if line.startswith(("TLS handshake done:", "Authorized for user:", "Article posted:"))))
    replies = [(line.split("] ", 1)[1].strip()) for line in (home / "NNTP").read_text().splitlines()
               if line.startswith("<<< [") and "] " in line]
    assert replies.count("340 Send article") == 2, replies
    for identifier in (SINGLE, CROSS):
        assert "240 Article received " + identifier in replies
        print(f"Stock tin POST -> 340 then 240 Article received {identifier}")

def block(reader, command, code):
    status = reader.command(command, code)
    lines = []
    while True:
        line = reader.reader.readline()
        if line == b".\r\n":
            return status, b"".join(lines)
        assert line, f"incomplete response to {command}"
        lines.append(line[1:] if line.startswith(b"..") else line)


def wait_stock(downstream, identifier):
    reply = wait_for("stock INN receipt of " + identifier, lambda: downstream.accepted(identifier))
    token = news("grephistory", identifier).strip()
    assert token.startswith("@") and token.endswith("@"), token
    print(f"Stock INN {reply}, token {token}")
    return token


def verify_post(downstream, reader, identifier, group, number, expected_groups):
    reply = reader.command("GROUP " + group, 211)
    print(f"Reader GROUP {group} -> {reply}")
    reply, raw = block(reader, "ARTICLE " + str(number), 220)
    assert reply.startswith(f"220 {number} {identifier} "), reply
    by_id, direct = block(reader, "ARTICLE " + identifier, 220)
    assert by_id.startswith(f"220 0 {identifier} ") and raw == direct
    msg = message_from_bytes(raw, policy=email.policy.default)
    assert str(msg["Message-ID"]) == identifier
    assert str(msg["Newsgroups"]) == expected_groups
    assert msg.get_content_type() == "text/plain"
    assert msg.get_content_charset() == "utf-8"
    assert msg.get_content().replace("\r\n", "\n") == MIME_TEXT, msg.get_content()
    info = str(msg["Injection-Info"])
    assert info.startswith('gonn; posting-host="'), info
    host = info.split('"', 2)[1]
    assert host == "127.0.0.1" or host.endswith(":127.0.0.1"), info
    path_host = host if host == "127.0.0.1" else host.rsplit(":", 1)[0]
    assert str(msg["Path"]).startswith(f"gonn!.POSTED.{path_host}!"), msg["Path"]
    assert msg["Date"] is not None
    stored = [line for line in retained_ids() if line == identifier]
    assert len(stored) == 1, stored
    sent = downstream.received(identifier)
    header, body = raw.split(b"\r\n\r\n", 1)
    without_xref = b"\r\n".join(line for line in header.split(b"\r\n")
                               if not line.startswith(b"Xref: "))
    assert sent == without_xref + b"\r\n\r\n" + body, sent
    print(f"Reader {reply}, local Xref {msg['Xref']}, MIME matched downstream wire.")
    return msg, body


def verify_negative_posts(downstream, reader):
    ids_before = set(retained_ids())
    offline_before = waiting("offline")
    cases = (
        ("denied", f"{ONE},local.blocked", (), "prohibited"),
        ("too-many", f"{ONE},{TWO},local.three,local.four,local.five,local.six", (), "crosspost limit"),
        ("moderated", f"{ONE},local.moderated", ("Approved: forged@checkpoint.example.test",), "prohibited"),
        ("control", ONE, ("Control: newgroup local.rejected",), "expected a cancel"),
        ("unowned-cancel", ONE, ("Control: cancel " + UPSTREAM,), "no active ownership"),
        ("unowned-supersedes", ONE, ("Supersedes: " + UPSTREAM,), "no active ownership"),
    )
    with NNTP(GONN_TLS_PORT, cert=CERT) as upstream:
        upstream.auth("fixture-injector", "fixture-inject-gonn")
        for name, groups, extra, error in cases:
            identifier = f"<post-{name}@checkpoint.example.test>"
            reply = submit(reader, identifier, groups, "Rejected " + name, extra, 441)
            assert error in reply, reply
            assert reader.command("ARTICLE " + identifier, 430).startswith("430 ")
            assert upstream.command("CHECK " + identifier, 238).startswith("238 " + identifier)
            assert not downstream.offered(identifier)
            print(f"Reader {name} -> 340 then {reply}, direct ARTICLE 430, transit CHECK 238.")

    assert set(retained_ids()) == ids_before
    assert waiting("offline") == offline_before
    assert waiting(STOCK) == 0
    assert reader.command("GROUP " + ONE, 211) == f"211 4 1 4 {ONE}"
    assert reader.command("STAT 4", 223).startswith("223 4 " + CROSS)
    assert reader.command("GROUP " + TWO, 211) == f"211 1 1 1 {TWO}"
    assert reader.command("STAT 1", 223).startswith("223 1 " + CROSS)


def submit(reader, identifier, groups, subject, extra=(), code=240):
    raw = draft(identifier, groups, subject, extra).replace("\n", "\r\n").encode()
    reader.command("POST", 340)
    stuffed = b"".join(b"." + line if line.startswith(b".") else line
                       for line in raw.splitlines(keepends=True))
    reader.conn.sendall(stuffed + b".\r\n")
    return reader.expect((code,))


def verify_owned_withdrawal(downstream, reader):
    identity = "posting.checkpoint.example.test"
    complaints = "abuse@checkpoint.example.test"
    submitted = "<owned-fixture@127.0.0.1>"
    original = f"<owned-fixture@{identity}>"
    replacement = f"<owned-replacement@{identity}>"
    cancellation = f"<owned-cancel@{identity}>"
    client_lock = "sha256:s/pmK/3grrz++29ce2/mQydzJuc7iqHn1nqcJiQTPMc="
    gonn("operator", "config", "set", "path-identity", identity)
    gonn("operator", "config", "set", "mail-complaints-to", complaints)

    reply = submit(reader, submitted, ONE, "Owned post with loopback Message-ID",
                   (f"Cancel-Lock: {client_lock}",))
    assert reply == f"240 Article received {original}", reply
    print(f"Authenticated wire submission {submitted} -> {reply}")
    wait_stock(downstream, original)
    _, raw = block(reader, "HEAD " + original, 221)
    stored = message_from_bytes(raw, policy=email.policy.default)
    forwarded = message_from_bytes(downstream.received(original), policy=email.policy.default)
    for name in ("Message-ID", "Path", "Injection-Info", "Cancel-Lock"):
        assert str(stored[name]) == str(forwarded[name]), (name, stored[name], forwarded[name])
        print(f"Stored and forwarded {name}: {stored[name]}")
    assert str(stored["Message-ID"]) == original
    assert str(stored["Path"]).startswith(f"{identity}!.POSTED.")
    assert f'mail-complaints-to="{complaints}"' in str(stored["Injection-Info"])
    assert 'posting-host="' in str(stored["Injection-Info"])
    original_locks = str(stored["Cancel-Lock"]).split()
    assert len(original_locks) == 2 and original_locks[0] == client_lock

    def withdraw(identifier, target, header, target_lock):
        reply = submit(reader, identifier, ONE, "Owner withdrawal", (f"{header} {target}",))
        assert reply == f"240 Article received {identifier}", reply
        wait_stock(downstream, identifier)
        forwarded = message_from_bytes(downstream.received(identifier), policy=email.policy.default)
        scheme, key = str(forwarded["Cancel-Key"]).split(":", 1)
        assert scheme == "sha256" and len(base64.b64decode(key, validate=True)) == 32
        digest = base64.b64encode(hashlib.sha256(key.encode("ascii")).digest()).decode("ascii")
        assert f"sha256:{digest}" == target_lock
        rejected = reader.command("STAT " + target, 430)
        wait_for(f"stock INN withdraws {target}", lambda: not inn_retains(target))
        print(f"{header} -> {reply}, {rejected}, stock INN removed target, verified site key")
        return str(forwarded["Cancel-Lock"])

    new_lock = withdraw(replacement, original, "Supersedes:", original_locks[1])
    assert new_lock != original_locks[1] and inn_retains(replacement)
    withdraw(cancellation, replacement, "Control: cancel", new_lock)


def checkpoint_posting(downstream, reverse):
    print(run("dpkg-query", "-W", "tin").strip())
    configure_reader()
    with NNTP(READER_PORT, cert=CERT) as unauthed:
        print("Reader POST without login -> " + unauthed.command("POST", 480))
    with NNTP(GONN_TLS_PORT, cert=CERT) as upstream:
        upstream.auth("fixture-injector", "fixture-inject-gonn")
        upstream.offer(UPSTREAM, article(UPSTREAM, ONE, "fixture-origin!not-for-mail"))
    wait_stock(downstream, UPSTREAM)
    with NNTP(INN_PORT, source="127.0.0.2") as origin:
        origin.auth("fixture-injector", "fixture-inject-inn")
        origin.offer(REVERSE, article(REVERSE, ONE, "reverse-origin!not-for-mail"))
    reply = wait_for("stock INN reverse delivery with posting enabled", lambda: reverse.accepted(REVERSE))
    print("Stock INN reverse relay while posting enabled -> " + reply)

    tin_posts()
    wait_stock(downstream, SINGLE)
    token = wait_stock(downstream, CROSS)
    wait_for("stock INN queue to settle",
             lambda: "outbound queue: 0 waiting\noutbound in flight: 0"
             in gonn("peer", "status", STOCK))
    with NNTP(READER_PORT, cert=CERT) as reader:
        reader.auth(POSTER, PASSWORD)
        print("Authenticated reader MODE READER -> " + reader.command("MODE READER", 200))
        verify_post(downstream, reader, SINGLE, ONE, 3, ONE)
        first, first_body = verify_post(downstream, reader, CROSS, ONE, 4, f"{ONE},{TWO}")
        second, second_body = verify_post(downstream, reader, CROSS, TWO, 1, f"{ONE},{TWO}")
        assert first_body == second_body
        assert str(first["Xref"]) == str(second["Xref"]) == f"gonn {ONE}:4 {TWO}:1"
        verify_negative_posts(downstream, reader)

    for identifier in (SINGLE, CROSS):
        commands = (b"TAKETHIS " + identifier.encode(), b"IHAVE " + identifier.encode())
        copies = sum(side == "client" and line.rstrip() in commands for _, side, line in downstream.lines())
        assert copies == 1, (identifier, copies)
    raw_inn = news("sm", "-R", token).encode()
    assert b"Newsgroups: local.one,local.two\r\n" in raw_inn
    assert raw_inn.split(b"\r\n\r\n", 1)[1].replace(b"\r\n..", b"\r\n.")[:-3] == first_body
    downstream.assert_login("gonn")
    reverse.assert_login("inn-fixture")
    print("Each tin post was delivered once. The crosspost's shared body and group numbers survived all rejected posts.")
    with NNTP(READER_PORT, cert=CERT) as reader:
        reader.auth(POSTER, PASSWORD)
        verify_owned_withdrawal(downstream, reader)
