"""Drive a bidirectional transit checkpoint with the Debian INN packages."""
import contextlib
import email.utils
import itertools
import re
import shutil
import socket
import socketserver
import ssl
import subprocess
import sys
import threading
import time
from pathlib import Path

ROOT = Path("/var/lib/gonn-checkpoint")
INSTALL = ROOT / "install"
GONN = INSTALL / "gonn"
SITE = INSTALL / "site"
FIXTURE = Path("/fixture")
INN_PORT = 2119
INN_TLS_PORT = 8563
GONN_TLS_PORT = 1564
DOWNSTREAM_TAP = 8119
REVERSE_TAP = 8118
REVERSE_TLS_CLIENT = 8117
OFFLINE_PORT = 18563


def run(*args, secret=None, cwd=None):
    input_data = (secret + "\n").encode() if secret is not None else None
    result = subprocess.run(args, input=input_data, capture_output=True, timeout=20, cwd=cwd)
    if result.returncode != 0:
        raise RuntimeError(f"{args}: {result.stderr.decode().strip()} {result.stdout.decode().strip()}")
    return result.stdout.decode()


def gonn(*args, secret=None):
    return run(str(GONN), "--site", str(SITE), *args, secret=secret, cwd=INSTALL)


def install_gonn():
    INSTALL.mkdir()
    shutil.copyfile("/usr/local/bin/gonn", GONN)
    GONN.chmod(0o700)
    gonn("init")
    assert {child.name for child in INSTALL.iterdir()} == {"gonn", "site"}


def news(*args):
    return run("runuser", "-u", "news", "--", *args)


def wait_for(description, check, seconds=20):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        observation = check()
        if observation:
            return observation
        time.sleep(0.1)
    raise RuntimeError(f"timed out waiting for {description}")


def listening(port):
    try:
        with socket.create_connection(("127.0.0.1", port), timeout=1):
            return True
    except OSError:
        return False


class Tap(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True

    def __init__(self, port, target):
        self.target = target
        self.events = []
        self.lock = threading.Lock()
        self.sessions = itertools.count()
        super().__init__(("127.0.0.1", port), TapConnection)
        threading.Thread(target=self.serve_forever, daemon=True).start()

    def record(self, session, side, line):
        if line.upper().startswith(b"AUTHINFO PASS "):
            line = b"AUTHINFO PASS [redacted]\r\n"
        with self.lock:
            self.events.append((session, side, line))

    def lines(self):
        with self.lock:
            return list(self.events)

    def offered(self, message_id):
        target = message_id.encode()
        return any(side == "client" and line.split() in (
            [b"CHECK", target], [b"TAKETHIS", target], [b"IHAVE", target],
        ) for _, side, line in self.lines())

    def received(self, message_id):
        target = message_id.encode()
        for session, side, line in self.lines():
            if side == "client" and line.rstrip() in (b"TAKETHIS " + target, b"IHAVE " + target):
                stream = [value for identity, direction, value in self.lines()
                          if identity == session and direction == "client"]
                command = stream.index(line)
                terminator = next((i for i in range(command + 1, len(stream))
                                   if stream[i] == b".\r\n"), None)
                if terminator is None:
                    continue
                return b"".join(part[1:] if part.startswith(b"..") else part
                                for part in stream[command + 1:terminator])
        return None

    def accepted(self, message_id):
        encoded = message_id.encode()
        offers = {}
        for session, side, line in self.lines():
            if side == "client" and line.startswith(b"IHAVE "):
                offers[session] = line.split()[1]
            elif side == "server":
                words = line.split()
                if words[:2] == [b"239", encoded]:
                    return line.rstrip().decode()
                if words[:1] in ([b"235"], [b"435"], [b"436"], [b"437"]):
                    if offers.pop(session, None) == encoded and words[0] == b"235":
                        return line.rstrip().decode()
        return None

    def assert_login(self, username):
        events = self.lines()
        for session, side, line in events:
            if side == "client" and line.rstrip() == b"AUTHINFO USER " + username.encode():
                codes = [value[:3] for identity, direction, value in events
                         if session == identity and direction == "server"]
                assert b"381" in codes and b"281" in codes, codes
                return
        raise AssertionError(f"no authenticated session for {username}")

    def show(self, name):
        print(name)
        for session, side, line in self.lines():
            if (line.startswith((b"AUTHINFO ", b"CHECK ", b"TAKETHIS ", b"IHAVE ", b"MODE STREAM"))
                    or side == "server" and re.match(rb"^[2345][0-9][0-9] ", line)):
                print(f"  {session} {side} {line.rstrip().decode(errors='replace')}")


class TapConnection(socketserver.BaseRequestHandler):
    def handle(self):
        session = next(self.server.sessions)
        try:
            with socket.create_connection(("127.0.0.1", self.server.target), timeout=10) as upstream:
                upstream.settimeout(None)
                worker = threading.Thread(target=self.pump, daemon=True,
                                          args=(session, "client", self.request, upstream))
                worker.start()
                self.pump(session, "server", upstream, self.request)
                worker.join(timeout=5)
        except OSError:
            # Availability probes, retries, and shutdown can close either side.
            pass

    def pump(self, session, side, source, destination):
        try:
            with source.makefile("rb") as lines:
                for line in lines:
                    self.server.record(session, side, line)
                    destination.sendall(line)
        except OSError:
            pass
        finally:
            with contextlib.suppress(OSError):
                destination.shutdown(socket.SHUT_WR)


@contextlib.contextmanager
def daemon(name, *args, cwd=None):
    with (ROOT / f"{name}.log").open("w") as log:
        proc = subprocess.Popen(args, stdout=log, stderr=subprocess.STDOUT, cwd=cwd)
        try:
            yield
            if proc.poll() is not None:
                raise RuntimeError(f"{name} stopped unexpectedly ({proc.returncode})")
        finally:
            if proc.poll() is None:
                proc.terminate()
                try:
                    proc.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    proc.wait()


class NNTP:
    def __init__(self, port, cert=None, source="127.0.0.1"):
        conn = socket.create_connection(("127.0.0.1", port), timeout=10, source_address=(source, 0))
        self.conn = (ssl.create_default_context(cafile=cert).wrap_socket(conn, server_hostname="localhost")
                     if cert else conn)
        self.reader = self.conn.makefile("rb")

    def __enter__(self):
        self.expect((200, 201))
        return self

    def __exit__(self, *_):
        self.reader.close()
        self.conn.close()

    def expect(self, codes):
        line = self.reader.readline()
        assert line[:3] in {str(code).encode() for code in codes}, (codes, line)
        return line.rstrip().decode()

    def command(self, command, *codes):
        self.conn.sendall(command.encode() + b"\r\n")
        return self.expect(codes)

    def auth(self, user, secret):
        self.command("AUTHINFO USER " + user, 381)
        self.command("AUTHINFO PASS " + secret, 281)

    def offer(self, message_id, raw, result=235):
        self.command("IHAVE " + message_id, 335)
        stuffed = b"".join(b"." + line if line.startswith(b".") else line
                           for line in raw.splitlines(keepends=True))
        self.conn.sendall(stuffed + b".\r\n")
        return self.expect((result,))


def article(message_id, groups, path, extra=()):
    return "\r\n".join((
        "From: Checkpoint <fixture@example.test>", "Subject: Stock INN relay checkpoint",
        "Date: " + email.utils.formatdate(usegmt=True), "Message-ID: " + message_id,
        "Newsgroups: " + groups, "Path: " + path, "MIME-Version: 1.0",
        "Content-Type: text/plain; charset=UTF-8", "Content-Transfer-Encoding: 8bit",
        *extra, "", ".first dot", "..second dot", "MIME payload café", "",
    )).encode()


def setup_inn():
    for name in ("incoming.conf", "innfeed.conf", "newsfeeds", "storage.conf"):
        shutil.copyfile(FIXTURE / name, Path("/etc/news") / name)
    inn = Path("/etc/news/inn.conf")
    local = {
        "domain": "example.test", "pathhost": "inn.example.test", "server": "127.0.0.1",
        "noreader": "true", "enableoverview": "false", "docancels": "auth",
    }
    lines = [line for line in inn.read_text().splitlines() if line.split(":", 1)[0] not in local]
    lines.extend(f"{key}: {value}" for key, value in local.items())
    inn.write_text("\n".join(lines) + "\n")
    # Initialize the stock active file before innd starts. Adding groups
    # through ctlinnd during startup can respawn its innfeed channel.
    with Path("/var/lib/news/active").open("a") as active:
        for group in ("local.one", "local.two", "local.blocked"):
            active.write(f"{group} 0000000000 0000000001 y\n")
    innfeed_spool = Path("/var/spool/news/innfeed")
    innfeed_spool.mkdir(exist_ok=True)
    shutil.chown(innfeed_spool, user="news", group="news")


def setup_tls():
    root = str(ROOT)
    run("openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
        "-subj", "/CN=inn.example.test", "-addext", "subjectAltName=DNS:inn.example.test",
        "-keyout", root + "/inn.key", "-out", root + "/inn.pem")
    (ROOT / "stunnel.conf").write_text(f"""foreground = yes
pid =
sslVersionMin = TLSv1.2

[gonn-to-inn]
accept = 127.0.0.1:{INN_TLS_PORT}
connect = 127.0.0.1:{DOWNSTREAM_TAP}
cert = {root}/inn.pem
key = {root}/inn.key

[inn-to-gonn]
client = yes
accept = 127.0.0.1:{REVERSE_TLS_CLIENT}
connect = 127.0.0.1:{GONN_TLS_PORT}
CAfile = {SITE}/tls/cert.pem
verifyChain = yes
checkHost = localhost
""")
    (ROOT / "inn.key").chmod(0o600)


def configure_gonn():
    gonn("operator", "config", "set", "path-identity", "gonn")
    gonn("operator", "config", "set", "reader.enabled", "false")
    for group in ("local.one", "local.two", "local.blocked"):
        gonn("operator", "group", "add", group)
    gonn("peer", "inbound", "set", "fixture-injector", "fixture-injector",
         "--password-file", "-", secret="fixture-inject-gonn")
    gonn("peer", "inbound", "set", "inn.example.test", "inn-fixture",
         "--password-file", "-", secret="fixture-inn-to-gonn")
    for peer, port in (("inn.example.test", INN_TLS_PORT), ("offline", OFFLINE_PORT)):
        gonn("peer", "outbound", "set", peer, f"127.0.0.1:{port}", "gonn",
             "--tls-ca", str(ROOT / "inn.pem"), "--tls-name", "inn.example.test",
             "--password-file", "-", secret="fixture-gonn-to-inn")
        gonn("peer", "subscription", "limit", peer, "local.*")
        gonn("peer", "subscription", "request", peer, "local.*")


def retained_ids():
    return [row.split("\t")[0] for row in gonn("storage", "buffer", "list", "default").splitlines()[1:]]


def inn_retains(message_id):
    token = news("grephistory", message_id).strip()
    if not (token.startswith("@") and token.endswith("@")):
        return False
    stored = subprocess.run(("runuser", "-u", "news", "--", "sm", "-R", token),
                            capture_output=True, timeout=20)
    return stored.returncode == 0 and f"Message-ID: {message_id}\r\n".encode() in stored.stdout


def check_local_withdrawals(gonn_feed, inn_feed, downstream):
    # RFC 8315 section 5.1 supplies the matching SHA-256 lock and key.
    lock = ("Cancel-Lock: sha256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA= "
            "sha256:s/pmK/3grrz++29ce2/mQydzJuc7iqHn1nqcJiQTPMc=")
    matching = "Cancel-Key: sha256:qv1VXHYiCGjkX/N1nhfYKcAeUn8bCVhrWhoKuBSnpMA="
    nonmatching = "Cancel-Key: sha256:d3Jvbmc="
    cases = (
        ("early", "local.one", (), (), True),
        ("unlocked-different-groups", "local.one,local.two", (), (), False),
        ("matching-key", "local.one", (lock,), (matching,), False),
        ("missing-key", "local.one", (lock,), (), True),
        ("nonmatching-key", "local.one", (lock,), (nonmatching,), True),
    )
    sites = (("gonn", gonn_feed, lambda target: target in retained_ids()),
             ("inn", inn_feed, inn_retains))
    path = "fixture-origin!not-for-mail"
    print("T-21B docancels=auth local withdrawal and gonn transit")
    for mechanism, header in (("cancel", "Control: cancel"), ("supersedes", "Supersedes:")):
        for case, groups, locks, keys, available in cases:
            results = []
            for site, feed, retains in sites:
                target = f"<{site}-{mechanism}-{case}-target@auth.checkpoint.example.test>"
                request = f"<{site}-{mechanism}-{case}-request@auth.checkpoint.example.test>"
                target_raw = article(target, groups, path, locks)
                if case != "early":
                    feed.offer(target, target_raw)
                    assert retains(target), f"{site} did not retain {target} before withdrawal"

                withdrawal = f"{header} {target}"
                reply = feed.offer(request, article(request, "local.one", path, (withdrawal, *keys)))
                if mechanism == "supersedes":
                    assert retains(request), f"{site} did not file replacement {request}"
                if site == "gonn":
                    relayed = wait_for(f"stock INN acceptance of {request}", lambda: downstream.accepted(request))
                    assert withdrawal.encode() + b"\r\n" in downstream.received(request)
                    results.append(f"gonn relay {relayed.split()[0]}")
                if case == "early":
                    feed.offer(target, target_raw)

                retained = retains(target)
                assert retained == available, f"{site} {mechanism} {case}: target available={retained}"
                results.append(f"{site} intake {reply.split()[0]}, target {'available' if retained else 'withdrawn'}")
            print(f"  {mechanism} {case}: " + "; ".join(results))


def waiting(peer):
    status = gonn("peer", "status", peer)
    return int(re.search(r"outbound queue: (\d+) waiting", status).group(1))


def checkpoint(downstream, reverse):
    assert not listening(1563) and not listening(1119), "gonn reader listener is active"
    with socket.create_connection(("127.0.0.1", INN_PORT), timeout=5,
                                  source_address=("127.0.0.3", 0)) as conn:
        assert conn.makefile("rb").readline().startswith(b"502 "), "INN reader login is active"
    with NNTP(GONN_TLS_PORT, cert=SITE / "tls/cert.pem") as gonn_feed, \
         NNTP(INN_PORT, source="127.0.0.2") as inn_feed:
        gonn_feed.auth("fixture-injector", "fixture-inject-gonn")
        inn_feed.auth("fixture-injector", "fixture-inject-inn")
        gonn_feed.command("GROUP local.one", 500)
        assert not listening(OFFLINE_PORT)

        crosspost = "<crosspost@checkpoint.example.test>"
        body = article(crosspost, "local.one,local.two", "fixture-origin!not-for-mail",
                       ("Distribution: checkpoint",))
        ingress = gonn_feed.offer(crosspost, body)
        result = wait_for("stock INN receipt of the crosspost", lambda: downstream.accepted(crosspost))
        wait_for("offline queue and settled healthy queue",
                 lambda: waiting("offline") == 1 and waiting("inn.example.test") == 0)
        assert retained_ids().count(crosspost) == 1
        forwarded = downstream.received(crosspost)
        assert forwarded == body.replace(b"Path: fixture-origin", b"Path: gonn!fixture-origin", 1), forwarded
        gonn_feed.command("IHAVE " + crosspost, 435)
        copies = sum(side == "client" and line.strip() in (
            b"TAKETHIS " + crosspost.encode(), b"IHAVE " + crosspost.encode(),
        ) for _, side, line in downstream.lines())
        assert copies == 1, f"outbound crosspost transferred {copies} times"
        token = news("grephistory", crosspost).strip()
        assert token.startswith("@") and token.endswith("@"), token
        stored = news("sm", "-R", token)
        assert "Newsgroups: local.one,local.two\r\n" in stored
        assert "Distribution: checkpoint\r\n" in stored
        assert stored.split("\r\n\r\n", 1)[1] == "..first dot\r\n...second dot\r\nMIME payload café\r\n.\r\n"
        print(f"Crosspost {ingress} -> {result} via INN token {token}")
        print("Two Newsgroups, one gonn retained ID, one forwarded MIME body, Distribution unchanged")
        print("Healthy stock INN queue settled while the offline peer kept one waiting ID")

        original = "<reverse@checkpoint.example.test>"
        reply = inn_feed.offer(original, article(original, "local.one", "reverse-origin!not-for-mail"))
        outcome = wait_for("stock innfeed delivery to gonn", lambda: reverse.accepted(original))
        wait_for("reverse article in the gonn cycbuff", lambda: original in retained_ids())
        print(f"Stock INN reverse article {reply} -> {outcome}")

        check_local_withdrawals(gonn_feed, inn_feed, downstream)
        wait_for("healthy INN queue drain after withdrawal checks",
                 lambda: "outbound queue: 0 waiting\noutbound in flight: 0"
                 in gonn("peer", "status", "inn.example.test"))

    downstream.assert_login("gonn")
    reverse.assert_login("inn-fixture")


def main(mode):
    ROOT.mkdir()
    print(run("dpkg-query", "-W", "inn2", "stunnel4").strip(), flush=True)
    print(f"TCP loopback endpoints: gonn TLS {GONN_TLS_PORT}, INN TLS {INN_TLS_PORT}, "
          f"innd {INN_PORT}, reverse INN tunnel {REVERSE_TLS_CLIENT}, offline {OFFLINE_PORT}")
    install_gonn()
    setup_inn()
    setup_tls()
    with Tap(DOWNSTREAM_TAP, INN_PORT) as downstream, Tap(REVERSE_TAP, REVERSE_TLS_CLIENT) as reverse:
        try:
            with daemon("gonn", str(GONN), "--site", str(SITE), "serve", cwd=INSTALL):
                wait_for("gonn listener", lambda: listening(GONN_TLS_PORT))
                configure_gonn()
                with daemon("stunnel", "stunnel4", str(ROOT / "stunnel.conf")):
                    wait_for("INN-side tunnel listeners", lambda: listening(REVERSE_TLS_CLIENT))
                    with daemon("innd", "runuser", "-u", "news", "--", "innd",
                                "-d", "-u", "-4", "127.0.0.1", "-P", str(INN_PORT)):
                        wait_for("INN listener", lambda: listening(INN_PORT))
                        if mode == "posting":
                            from posting import checkpoint_posting
                            checkpoint_posting(downstream, reverse)
                        else:
                            checkpoint(downstream, reverse)
                            if mode == "release":
                                from release import checkpoint_release
                                checkpoint_release(downstream, reverse)
        except Exception:
            logs = [*(ROOT / f"{name}.log" for name in ("innd", "gonn", "stunnel", "chromedriver")),
                    Path("/var/log/news/innfeed.log"), Path("/var/log/news/innfeed.status")]
            for path in logs:
                if path.exists():
                    log = "\n".join(path.read_text(errors="replace").splitlines()[-25:])
                    for secret in ("fixture-gonn-to-inn", "fixture-inn-to-gonn",
                                   "fixture-inject-inn", "fixture-inject-gonn"):
                        log = log.replace(secret, "[redacted]")
                    print(f"{path.name} tail\n" + log)
            raise
        finally:
            downstream.show("gonn -> stunnel -> stock innd")
            reverse.show("stock innfeed -> stunnel -> gonn")
    print({
        "relay": "T-21 stock INN relay and T-21B auth checkpoints passed",
        "release": "T-25 transit release relay checkpoint passed",
        "posting": "T-32 posting release checkpoint passed",
    }[mode])


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "relay")
