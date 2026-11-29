"""Operator-invoked Linux transit load and abrupt-restart smoke test."""
import contextlib
import json
import os
import signal
import socketserver
import sqlite3
import ssl
import subprocess
import sys
import threading
import time

from run import (
    GONN, GONN_TLS_PORT, INSTALL, NNTP, OFFLINE_PORT, ROOT, SITE,
    article, gonn, install_gonn, retained_ids, wait_for, waiting,
)

CERT = SITE / "tls/cert.pem"
KEY = SITE / "tls/key.pem"
HEALTHY_PORTS = {"healthy-a": 8563, "healthy-b": 8564}
PAYLOAD = (b"0123456789abcdef" * 4 + b"\r\n") * 128
INGRESS_LIMIT = 150


class Sink(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True

    def __init__(self, port):
        self.tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        self.tls.load_cert_chain(CERT, KEY)
        self.lock = threading.Lock()
        self.ids = []
        self.known = set()
        super().__init__(("127.0.0.1", port), SinkHandler)
        self.thread = threading.Thread(target=self.serve_forever, daemon=True)
        self.thread.start()

    def __exit__(self, *_):
        self.shutdown()
        self.server_close()
        self.thread.join()

    def snapshot(self):
        with self.lock:
            return list(self.ids)


class SinkHandler(socketserver.BaseRequestHandler):
    def handle(self):
        try:
            self.request.settimeout(10)
            with self.server.tls.wrap_socket(self.request, server_side=True) as conn:
                with conn.makefile("rb") as reader:
                    self.exchange(conn, reader)
        except (OSError, EOFError):
            # A SIGKILL can interrupt a transfer; the gonn queue can retry.
            pass

    def exchange(self, conn, reader):
        conn.sendall(b"201 manual-smoke transit receiver\r\n")
        if reader.readline() != b"AUTHINFO USER gonn\r\n":
            return
        conn.sendall(b"381 Password required\r\n")
        if reader.readline() != b"AUTHINFO PASS fixture-load-egress\r\n":
            return
        conn.sendall(b"281 Authentication accepted\r\n")
        for raw in reader:
            command, _, args = raw.rstrip(b"\r\n").partition(b" ")
            if command == b"CAPABILITIES":
                conn.sendall(b"101 Capabilities follow\r\nVERSION 2\r\nSTREAMING\r\n.\r\n")
            elif command == b"CHECK":
                with self.server.lock:
                    existing = args in self.server.known
                conn.sendall((b"438 " if existing else b"238 ") + args + b"\r\n")
            elif command == b"TAKETHIS":
                for line in reader:
                    if line == b".\r\n":
                        break
                else:
                    return
                with self.server.lock:
                    if args not in self.server.known:
                        self.server.ids.append(args.decode("ascii"))
                        self.server.known.add(args)
                conn.sendall(b"239 " + args + b"\r\n")
            elif command == b"QUIT":
                conn.sendall(b"205 Connection closing\r\n")
                return
            else:
                return


def setup_peers():
    gonn("operator", "config", "set", "path-identity", "gonn-load")
    gonn("operator", "group", "add", "local.load")
    gonn("peer", "inbound", "set", "load-upstream", "load-upstream",
         "--password-file", "-", secret="fixture-load-ingress")
    for peer, port in {**HEALTHY_PORTS, "offline": OFFLINE_PORT}.items():
        gonn("peer", "outbound", "set", peer, f"127.0.0.1:{port}", "gonn",
             "--tls-ca", str(CERT), "--tls-name", "localhost", "--password-file", "-",
             secret="fixture-load-egress")
        gonn("peer", "subscription", "limit", peer, "local.load")
        gonn("peer", "subscription", "request", peer, "local.load")


def transmit(feed, message_id):
    raw = article(message_id, "local.load", "load-origin!not-for-mail")
    body = raw.split(b"\r\n\r\n", 1)[0] + b"\r\n\r\n" + PAYLOAD
    feed.conn.sendall(b"TAKETHIS " + message_id.encode() + b"\r\n" + body + b".\r\n")
    assert feed.expect((239,)).split()[1] == message_id
    return len(body)


class Ingest:
    def __init__(self):
        self.ids = []
        self.sent = 0
        self.ack_bytes = 0
        self.error = None
        self.ready = threading.Event()
        self.done = threading.Event()
        self.thread = threading.Thread(target=self.run, daemon=True)
        self.thread.start()

    def run(self):
        try:
            with NNTP(GONN_TLS_PORT, cert=CERT) as feed:
                feed.auth("load-upstream", "fixture-load-ingress")
                self.started = time.monotonic()
                self.ready.set()
                while True:
                    self.sent += 1
                    message_id = f"<load-{self.sent:06d}@checkpoint.example.test>"
                    self.ack_bytes += transmit(feed, message_id)
                    self.ids.append(message_id)
                    scheduled = self.started + self.sent / INGRESS_LIMIT
                    delay = scheduled - time.monotonic()
                    if delay > 0:
                        time.sleep(delay)
        except Exception as error:
            self.error = error
        finally:
            self.done.set()


def launch_gonn():
    start = time.monotonic()
    with (ROOT / "gonn-load.log").open("ab") as log:
        process = subprocess.Popen([str(GONN), "--site", str(SITE), "serve"],
                                   stdout=log, stderr=subprocess.STDOUT, cwd=INSTALL)
    try:
        deadline = start + 15
        while time.monotonic() < deadline:
            if process.poll() is not None:
                raise RuntimeError(f"gonn exited with {process.returncode}")
            try:
                if "gonn is running" in gonn("stats"):
                    return process, time.monotonic() - start
            except RuntimeError:
                pass
            time.sleep(0.002)
        raise TimeoutError("gonn control socket did not become ready")
    except BaseException:
        if process.poll() is None:
            process.kill()
            process.wait()
        raise


def queue_ids(peer):
    database = SITE / "peers" / peer / "outbound.sqlite"
    with contextlib.closing(sqlite3.connect(database.as_uri() + "?mode=ro", uri=True)) as db:
        rows = db.execute("SELECT message_id FROM entries ORDER BY queued_at DESC, sequence DESC")
        return [row[0] for row in rows]


def queue_idle(peer):
    return "outbound queue: 0 waiting\noutbound in flight: 0" in gonn("peer", "status", peer)


def smoke(seconds):
    process, _ = launch_gonn()
    try:
        setup_peers()
        with Sink(HEALTHY_PORTS["healthy-a"]) as healthy_a, Sink(HEALTHY_PORTS["healthy-b"]) as healthy_b:
            ingest = Ingest()
            wait_for("authenticated load producer", ingest.ready.is_set)
            if ingest.done.wait(seconds):
                raise RuntimeError("load producer stopped before SIGKILL") from ingest.error
            healthy_during = [len(sink.snapshot()) for sink in (healthy_a, healthy_b)]
            # Capture the time boundary before killing a live producer's daemon.
            killed_at = time.monotonic()
            process.kill()
            assert process.wait(timeout=5) == -signal.SIGKILL
            ingest.thread.join(timeout=5)
            assert ingest.done.is_set() and ingest.error is not None
            assert min(healthy_during) > 0 and len(ingest.ids) > 10

            process, restart = launch_gonn()
            before_fresh = set(retained_ids())
            offline_backlog = queue_ids("offline")
            assert waiting("offline") == len(offline_backlog)
            expected_old = [message_id for message_id in offline_backlog if message_id in before_fresh]
            assert expected_old, "no recoverable offline catch-up"
            assert expected_old == sorted(expected_old, reverse=True)

            with NNTP(GONN_TLS_PORT, cert=CERT) as feed:
                feed.auth("load-upstream", "fixture-load-ingress")
                fresh = "<fresh-after-restart@checkpoint.example.test>"
                transmit(feed, fresh)

            with Sink(OFFLINE_PORT) as restored:
                catchup_start = time.monotonic()
                expected = [fresh, *expected_old]
                wait_for("restored downstream catches up and settles",
                         lambda: len(restored.snapshot()) >= len(expected) and queue_idle("offline"),
                         seconds=max(45, len(expected) / 60))
                delivered = restored.snapshot()
                catchup = time.monotonic() - catchup_start
                assert delivered == expected, f"newest-first mismatch: {delivered[:8]} vs {expected[:8]}"
            wait_for("both healthy queues settle after restart",
                     lambda: all(queue_idle(peer) for peer in HEALTHY_PORTS),
                     seconds=max(45, len(expected) / 60))
            acked = set(ingest.ids)
            elapsed = killed_at - ingest.started
            available = set(expected_old)
            print(json.dumps({
                "logical_guest_cpus": os.cpu_count(),
                "configured_ingress_limit_per_second": INGRESS_LIMIT,
                "sample_seconds": round(elapsed, 3),
                "acknowledged_before_restart": len(acked),
                "unacknowledged_at_kill": ingest.sent - len(acked),
                "acknowledged_articles_per_second": round(len(acked) / elapsed, 1),
                "acknowledged_article_MiB_per_second": round(ingest.ack_bytes / elapsed / (1 << 20), 2),
                "healthy_received_during_load": healthy_during,
                "healthy_acknowledged_ids_missing_after_catchup": [
                    len(acked - set(sink.snapshot())) for sink in (healthy_a, healthy_b)
                ],
                "restart_process_to_control_ms": round(restart * 1000, 1),
                "offline_queue_entries_after_restart": len(offline_backlog),
                "offline_backlog_bodies_available_after_restart": len(available),
                "acknowledged_bodies_missing_after_restart": len(acked - before_fresh),
                "acknowledged_ids_missing_from_offline_catchup": len(acked - available),
                "unacknowledged_ids_retained": len(before_fresh - acked),
                "offline_catchup_delivered_with_fresh_id": len(delivered),
                "offline_catchup_seconds": round(catchup, 3),
                "offline_first_delivered": delivered[:4],
                "offline_last_delivered": delivered[-3:],
            }, indent=2))
    finally:
        if process.poll() is None:
            process.terminate()
            try:
                process.wait(timeout=10)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()


if __name__ == "__main__":
    duration = int(sys.argv[1])
    if not 5 <= duration <= 300:
        raise SystemExit("Load duration must be between 5 and 300 seconds")
    ROOT.mkdir()
    install_gonn()
    try:
        smoke(duration)
    except Exception:
        log = ROOT / "gonn-load.log"
        if log.exists():
            print("\n".join(log.read_text(errors="replace").splitlines()[-25:]))
        raise
