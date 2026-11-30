"""Operator reader smoke with stock tin and a direct NNRP transcript."""
import contextlib
import email.utils
import errno
import fcntl
import os
import pty
import re
import select
import shutil
import signal
import socket
import ssl
import struct
import subprocess
import termios
import time
from pathlib import Path

ROOT = Path("/var/lib/gonn-reader-smoke")
INSTALL = ROOT / "install"
SITE = INSTALL / "site"
BINARY = INSTALL / "gonn"
CERT = SITE / "tls/cert.pem"
SERVER = "127.0.0.1"
TRANSIT_PORT = 1564
READER_PORT = 1563
READER = "tin-fixture"
READER_PASSWORD = "fixture-reader-only"
FEED = "feed-fixture"
FEED_PASSWORD = "fixture-feed-only"
IDENTITY = "reader.example.test"

VISIBLE = "local.visible"
OTHER = "local.other"
HIDDEN = "local.hidden"
EXPIRING = "local.expiring"


def message_id(name):
    return f"<{name}@reader.example.test>"


PRE = message_id("pre-reader")
CROSS = message_id("crosspost")
EXPIRED = message_id("expiring")
LAST = message_id("survivor")
PRIVATE = message_id("private-only")

SUBJECTS = ("Retained before activation", "Visible crosspost", "Expirable article", "Survivor after expiry")
BODIES = ("TIN-PRE-READER-PAYLOAD", "TIN-CROSSPOST-PAYLOAD", "TIN-EXPIRING-PAYLOAD", "TIN-SURVIVOR-PAYLOAD")
CROSS_GROUPS = f"{VISIBLE},{OTHER},{HIDDEN}"


def wait_for(check, label, timeout=12):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        result = check()
        if result:
            return result
        time.sleep(0.03)
    raise TimeoutError(label)


def run(*args, secret=None, cwd=None):
    return subprocess.run(args, input=None if secret is None else secret + "\n",
                          capture_output=True, text=True, check=True, cwd=cwd, timeout=20).stdout


def gonn(*args, secret=None):
    return run(str(BINARY), "--site", str(SITE), *args, secret=secret, cwd=INSTALL)


class Session:
    def __init__(self, port, trace=False):
        context = ssl.create_default_context(cafile=CERT)
        raw = socket.create_connection((SERVER, port), timeout=5)
        self.conn = context.wrap_socket(raw, server_hostname=SERVER)
        self.reader = self.conn.makefile("rb")
        self.trace = trace

    def __enter__(self):
        self.expect(201)
        if self.trace:
            print(f"TLS {self.conn.version()} with verified server {SERVER}")
        return self

    def __exit__(self, *_):
        self.reader.close()
        self.conn.close()

    def expect(self, code):
        line = self.reader.readline()
        assert line.startswith(f"{code} ".encode()), (code, line)
        decoded = line.decode().rstrip()
        if self.trace:
            print("< " + decoded)
        return decoded

    def command(self, command, code):
        if self.trace:
            print("> " + ("AUTHINFO PASS [redacted]" if command.startswith("AUTHINFO PASS ") else command))
        self.conn.sendall(command.encode() + b"\r\n")
        return self.expect(code)

    def multiline(self, command, code, show=True):
        status = self.command(command, code)
        lines = []
        while True:
            line = self.reader.readline()
            if line == b".\r\n":
                break
            assert line, f"truncated block for {command}"
            lines.append(line[1:] if line.startswith(b"..") else line)
        if self.trace and show:
            for line in lines:
                print("< " + line.decode().rstrip())
            print("< .")
        return status, lines

    def auth(self, user, secret, code=281):
        self.command("AUTHINFO USER " + user, 381)
        self.command("AUTHINFO PASS " + secret, code)

    def offer(self, identifier, groups, subject, body, extra=()):
        self.command("IHAVE " + identifier, 335)
        strings = (
            "From: Fixture <fixture@reader.example.test>", "Subject: " + subject,
            "Date: " + email.utils.formatdate(usegmt=True), "Message-ID: " + identifier,
            "Newsgroups: " + groups, "Path: fixture-origin!not-for-mail",
            "MIME-Version: 1.0", "Content-Type: text/plain; charset=UTF-8",
            *extra, "", body, "",
        )
        self.conn.sendall("\r\n".join(strings).encode() + b".\r\n")
        self.expect(235)


def setup():
    for group in (VISIBLE, OTHER, HIDDEN, EXPIRING):
        gonn("operator", "group", "add", group)
    gonn("operator", "config", "set", "path-identity", IDENTITY)
    gonn("peer", "inbound", "set", "fixture-source", FEED, "--password-file", "-", secret=FEED_PASSWORD)
    gonn("storage", "buffer", "add", "expire-demo", "--size", "1MiB")
    gonn("storage", "rule", "set", "expire-demo", "--groups", EXPIRING,
         "--to", "expire-demo", "--before", "default")
    gonn("storage", "sync")
    with contextlib.suppress(ConnectionRefusedError):
        with socket.create_connection((SERVER, READER_PORT), timeout=1):
            raise AssertionError("reader listener was enabled before transit ingestion")

    with Session(TRANSIT_PORT, trace=True) as feed:
        feed.auth(FEED, FEED_PASSWORD)
        feed.offer(PRE, VISIBLE, SUBJECTS[0], BODIES[0])
        feed.offer(CROSS, CROSS_GROUPS, SUBJECTS[1], BODIES[1],
                   (f"Xref: upstream.example {VISIBLE}:99 {OTHER}:98 {HIDDEN}:97",))
        feed.offer(EXPIRED, f"{VISIBLE},{EXPIRING}", SUBJECTS[2], BODIES[2])
        feed.offer(LAST, VISIBLE, SUBJECTS[3], BODIES[3])
        feed.offer(PRIVATE, HIDDEN, "Private article", "TIN-PRIVATE-PAYLOAD")
    gonn("user", "add", READER, "--groups", VISIBLE + "," + OTHER,
         "--password-file", "-", secret=READER_PASSWORD)
    gonn("operator", "config", "set", "reader.enabled", "true")


def direct_before_expiry():
    print("\nDirect reader NNRP before expiry")
    with Session(READER_PORT, trace=True) as blocked:
        blocked.command("LIST ACTIVE", 480)
        blocked.auth(FEED, FEED_PASSWORD, 481)
    with Session(READER_PORT, trace=True) as reader:
        reader.auth(READER, READER_PASSWORD)
        _, active = reader.multiline("LIST ACTIVE", 215)
        assert {line.split()[0].decode() for line in active} == {VISIBLE, OTHER}, active
        reader.command("GROUP " + HIDDEN, 411)
        reader.command("ARTICLE " + PRIVATE, 430)
        reader.command("GROUP " + VISIBLE, 211)
        _, overview = reader.multiline("OVER 1-4", 224)
        assert [line.split(b"\t")[4].decode() for line in overview] == [PRE, CROSS, EXPIRED, LAST]
        status, number = reader.multiline("ARTICLE 2", 220)
        assert status.startswith("220 2 " + CROSS)
        status, current = reader.multiline("ARTICLE", 220, show=False)
        assert status.startswith("220 2 " + CROSS)
        status, by_id = reader.multiline("ARTICLE " + CROSS, 220, show=False)
        assert status.startswith("220 0 " + CROSS)
        assert number == current == by_id
        assert f"Newsgroups: {CROSS_GROUPS}\r\n".encode() in number
        assert f"Xref: {IDENTITY} {VISIBLE}:2 {OTHER}:1\r\n".encode() in number
        assert BODIES[1].encode() + b"\r\n" in number
        assert not any(b"upstream.example" in line for line in number)
        print("Direct ARTICLE number, current and Message-ID produced identical article bytes.")


def direct_after_expiry():
    print("\nDirect reader NNRP after expiry")
    with Session(READER_PORT, trace=True) as reader:
        reader.auth(READER, READER_PASSWORD)
        _, remaining = reader.multiline("LISTGROUP " + VISIBLE, 211)
        assert remaining == [b"1\r\n", b"2\r\n", b"4\r\n"], remaining
        _, overview = reader.multiline("OVER 1-4", 224)
        assert [line.split(b"\t")[4].decode() for line in overview] == [PRE, CROSS, LAST]
        reader.command("ARTICLE 3", 423)
        reader.command("ARTICLE " + EXPIRED, 430)
        _, legacy = reader.multiline("BODY 1", 222)
        assert legacy == [BODIES[0].encode() + b"\r\n"]
        _, surviving = reader.multiline("BODY 4", 222)
        assert surviving == [BODIES[3].encode() + b"\r\n"]


ANSI = re.compile(rb"\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\a]*(?:\a|\x1b\\)|[@-_])")


class Tin:
    def __init__(self, name):
        home = ROOT / name
        home.mkdir(mode=0o700)
        (home / ".tin").mkdir()
        (home / ".tin/tinrc").write_text(
            f"tls_ca_cert_file={CERT}\n"
            "show_only_unread_arts=OFF\n"
            "show_only_unread_groups=OFF\n"
            "confirm_choice=0\n"
            "use_color=OFF\n"
        )
        auth = home / ".newsauth"
        auth.write_text(f"{SERVER} {READER_PASSWORD} {READER}\n")
        auth.chmod(0o600)
        newsrc = home / ".newsrc"
        newsrc.write_text(f"{VISIBLE}:\n{OTHER}:\n")
        env = {**os.environ, "TIN_HOMEDIR": str(home), "HOME": str(home), "TERM": "xterm", "LC_ALL": "C.UTF-8"}
        self.pid, self.fd = pty.fork()
        if self.pid == 0:
            fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", 28, 100, 0, 0))
            os.execvpe("tin", ["tin", "-r", "-g", SERVER, "-p", str(READER_PORT), "-T", "-A",
                               "-f", str(newsrc)], env)
        self.output = bytearray()
        self.last_screen = 0

    def __enter__(self):
        return self

    def __exit__(self, exc, _, __):
        if exc is not None:
            print("tin terminal output on failure")
            print(self.plain(self.output).decode(errors="replace"))
        with contextlib.suppress(ProcessLookupError):
            os.kill(self.pid, signal.SIGTERM)
        with contextlib.suppress(ChildProcessError):
            os.waitpid(self.pid, 0)
        os.close(self.fd)

    @staticmethod
    def plain(content):
        return ANSI.sub(b"", content).replace(b"\x0f", b"").replace(b"\x0e", b"")

    def send(self, keys):
        self.last_screen = len(self.output)
        os.write(self.fd, keys)

    def seen(self, *labels, any_of=()):
        def matched():
            if select.select([self.fd], [], [], 0.1)[0]:
                try:
                    self.output.extend(os.read(self.fd, 32768))
                except OSError as error:
                    if error.errno == errno.EIO:
                        raise RuntimeError("tin closed before reaching " + repr(labels)) from error
                    raise
            plain = self.plain(self.output[self.last_screen:])
            required = all(label.encode() in plain for label in labels)
            alternative = not any_of or any(label.encode() in plain.lower() for label in any_of)
            return plain if required and alternative else None

        return wait_for(matched, "tin screen did not show " + repr(labels or any_of))


def tin_before_expiry():
    print("\nStock tin terminal before expiry")
    with Tin("tin-before") as tin:
        groups = tin.seen("TLS handshake done", "Authorized for user: " + READER,
                          "Group Selection", VISIBLE, OTHER)
        assert HIDDEN.encode() not in groups
        print(f"tin authenticated over TLS as {READER} and displayed {VISIBLE} and {OTHER}.")
        if b"does not have Xref:" in groups:
            print("tin reported that overview omitted Xref and selected its XHDR XREF fallback.")
        tin.send(b"\r")
        tin.seen(*SUBJECTS)
        print("tin overview displayed " + ", ".join(SUBJECTS))
        tin.send(b"\r")
        tin.seen(BODIES[0])
        print("tin article viewer displayed " + BODIES[0])
        tin.send(b"n")
        tin.seen(BODIES[1])
        print("tin article viewer displayed " + BODIES[1])
        print("\nExpire the isolated fixture body while tin has the old overview")
        print(gonn("storage", "buffer", "drain", "expire-demo").strip())
        print(gonn("operator", "expire").strip())
        tin.send(b"n")
        markers = ("unavailable", "not available", "expired")
        unavailable = tin.seen(any_of=markers)
        assert BODIES[2].encode() not in unavailable
        lines = unavailable.decode(errors="replace").splitlines()
        status = next(line.strip() for line in lines
                      if any(marker in line.lower() for marker in markers))
        print("tin expired-article status: " + status)


def tin_after_expiry():
    print("\nStock tin terminal after expiry")
    with Tin("tin-after") as tin:
        tin.seen(VISIBLE, OTHER)
        tin.send(b"\r")
        overview = tin.seen(SUBJECTS[0], SUBJECTS[1], SUBJECTS[3])
        assert SUBJECTS[2].encode() not in overview
        print("tin overview showed three surviving articles and omitted the expired subject.")


def main():
    ROOT.mkdir()
    INSTALL.mkdir()
    shutil.copyfile("/usr/local/bin/gonn", BINARY)
    BINARY.chmod(0o700)
    gonn("init")
    print(run("dpkg-query", "-W", "tin").strip())
    version = subprocess.run(("tin", "-V"), text=True, stdout=subprocess.PIPE,
                             stderr=subprocess.STDOUT, check=True).stdout.strip()
    print(version)
    with (ROOT / "gonn.log").open("w") as log:
        daemon = subprocess.Popen((str(BINARY), "--site", str(SITE), "serve"),
                                  stdout=log, stderr=subprocess.STDOUT, cwd=INSTALL)
        try:
            def ready():
                try:
                    return "gonn is running" in gonn("stats")
                except subprocess.CalledProcessError:
                    return False

            wait_for(ready, "gonn control socket did not become ready")
            setup()
            direct_before_expiry()
            tin_before_expiry()
            direct_after_expiry()
            tin_after_expiry()
        finally:
            daemon.terminate()
            daemon.wait(timeout=10)
    print("T-29 stock tin and direct NNRP reader smoke passed.")


if __name__ == "__main__":
    main()
