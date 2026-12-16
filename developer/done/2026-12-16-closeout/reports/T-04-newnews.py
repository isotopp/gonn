"""Compare gonn's NEWNEWS with nnrpd 2.7.3. Runs in the image of
developer/done/2026-11-29-gonn/inn-relay; T-04.md has the commands."""
import datetime
import sys
import time
from pathlib import Path

sys.path.insert(0, "/fixture")
from run import (GONN, GONN_TLS_PORT, INN_PORT, INSTALL, ROOT, SITE, NNTP, article, daemon,
                 gonn, install_gonn, listening, news, run, setup_inn, wait_for)

GROUPS = ("comp.lang.c", "comp.lang.go", "comp.misc", "misc.test", "alt.hidden")
NNRPD_PORT, READER_PORT = 1219, 1563
CERT = SITE / "tls/cert.pem"
UTC = datetime.timezone.utc


def configure_inn():
    setup_inn()
    etc = Path("/etc/news")
    conf = [line for line in (etc / "inn.conf").read_text().splitlines()
            if line.split(":", 1)[0] not in ("enableoverview", "ovmethod")]
    (etc / "inn.conf").write_text("\n".join(conf) + "\nenableoverview: true\novmethod: tradindexed\n")
    (etc / "newsfeeds").write_text("ME:*::\n")
    (etc / "incoming.conf").write_text('peer injector {\n hostname: "127.0.0.2"\n patterns: "*"\n}\n')
    # The client's address selects the account: all, limited, no NEWNEWS.
    (etc / "readers.conf").write_text("".join(
        f'auth "{name}" {{\n hosts: "{host}"\n default: "{name}"\n}}\n'
        f'access "{name}" {{\n users: "{name}"\n newsgroups: "{groups}"\n{extra}}}\n'
        for name, host, groups, extra in (
            ("all", "127.0.0.1", "*", ""), ("limited", "127.0.0.3", "*,!alt.hidden", ""),
            ("denied", "127.0.0.4", "*", ' access: "RP"\n'))))
    with Path("/var/lib/news/active").open("a") as active:
        active.writelines(f"{group} 0000000000 0000000001 y\n" for group in GROUPS)


def configure_gonn():
    gonn("config", "set", "path-identity", "gonn")
    gonn("config", "set", "reader.enabled", "true")
    for group in GROUPS:
        gonn("group", "add", group)
    gonn("peer", "inbound", "set", "injector", "injector", "--password-file", "-", secret="inject-only")
    for name, groups in (("all", "*"), ("limited", "*,!alt.hidden")):
        gonn("reader", "add", name, "--groups", groups, "--password-file", "-", secret="fixture-reader-only")


def feed(feeds, name, groups, extra=(), age=0):
    identifier = f"<{name}@example.test>"
    raw = article(identifier, groups, "origin!not-for-mail", extra)
    if age:
        date = datetime.datetime.now(UTC) - datetime.timedelta(seconds=age)
        raw = b"\r\n".join(date.strftime("Date: %a, %d %b %Y %H:%M:%S GMT").encode()
                           if line.startswith(b"Date: ") else line for line in raw.split(b"\r\n"))
    print(name, groups, *extra, "|", *(conn.offer(identifier, raw)[:3] for conn in feeds))


def ask(conn, command):
    conn.conn.sendall(command.encode() + b"\r\n")
    status = conn.reader.readline().decode().strip()
    names = []
    while status.startswith("230"):
        line = conn.reader.readline().decode().strip()
        if line == ".":
            break
        names.append(line.strip("<>").replace("@example.test", ""))
    return status, names


def compare(conns, account, wildmat, when):
    command = " ".join(("NEWNEWS", wildmat, when)).strip()
    (gonn_status, ours), (inn_status, theirs) = (ask(conn, command) for conn in conns)
    # The two file a cancel in different groups, which is no matter of NEWNEWS.
    filing = " (cancel filed elsewhere)" if ("cancel-request" in ours) != ("cancel-request" in theirs) else ""
    ours, theirs = ([name for name in names if name != "cancel-request"] for names in (ours, theirs))
    if gonn_status[:3] != inn_status[:3]:
        verdict = "CODE"
    elif set(ours) != set(theirs):
        verdict = "SET"
    elif len(ours) != len(theirs):
        verdict = "REPEATED"
    else:
        verdict = "same" if ours == theirs else "same, order differs"
    print(f"{verdict}{filing} | {account} | {command}\n    gonn {gonn_status} | {' '.join(ours)}"
          f"\n    INN  {inn_status} | {' '.join(theirs)}")


def checkpoint():
    with NNTP(GONN_TLS_PORT, cert=CERT) as gonn_feed, NNTP(INN_PORT, source="127.0.0.2") as inn_feed:
        gonn_feed.auth("injector", "inject-only")
        feeds = (gonn_feed, inn_feed)
        feed(feeds, "old-c", "comp.lang.c")
        feed(feeds, "old-misc", "misc.test")
        time.sleep(3)
        cut = datetime.datetime.now(UTC)
        time.sleep(3)
        feed(feeds, "new-c", "comp.lang.c")
        feed(feeds, "new-c-dated-yesterday", "comp.lang.c", age=86400)
        feed(feeds, "new-misc", "misc.test")
        feed(feeds, "cross-inside", "comp.lang.c,comp.misc")
        feed(feeds, "cross-outside", "comp.lang.go,misc.test")
        feed(feeds, "cross-hidden", "alt.hidden,misc.test")
        feed(feeds, "hidden", "alt.hidden")
        feed(feeds, "cancelled", "comp.misc")
        feed(feeds, "cancel-request", "comp.misc", ("Control: cancel <cancelled@example.test>",))
        time.sleep(2)
        time.sleep(1.1 - time.time() % 1)
        edge = datetime.datetime.now(UTC)
        feed(feeds, "edge", "comp.misc")
        assert time.time() // 1 == edge.timestamp() // 1, "the edge article took too long"
        time.sleep(2)

    with NNTP(READER_PORT, cert=CERT) as ours, NNTP(NNRPD_PORT) as theirs, \
         NNTP(READER_PORT, cert=CERT) as ours_limited, NNTP(NNRPD_PORT, source="127.0.0.3") as theirs_limited, \
         NNTP(NNRPD_PORT, source="127.0.0.4") as theirs_denied:
        ours.auth("all", "fixture-reader-only")
        ours_limited.auth("limited", "fixture-reader-only")
        everyone, limited = (ours, theirs), (ours_limited, theirs_limited)
        since = cut.strftime("%Y%m%d %H%M%S GMT")
        for wildmat in ("*", "comp.*", "comp.*,misc.*", "comp.*,!comp.lang.*", "comp.*,!comp.lang.*,comp.lang.c",
                        "*,!comp.*", "*,!control.*", "comp.lang.c", "comp.lang.c,comp.misc", "comp.lang.c,comp.lang.c",
                        "comp.lang.?", "COMP.*", "nosuch.*", "nosuch.group", "*,!*", "!*", "!comp.*", "!comp.*,misc.*",
                        "comp.lang.[cg]", "comp.lang.[cg]*", "comp.\\*", "@comp.*", "comp.*,@comp.lang.*",
                        ",", "comp.*,", "comp.*,,misc.*", "comp.*,!", "comp.*,!!misc.*", "["):
            compare(everyone, "all", wildmat, since)
        for wildmat in ("*", "alt.*", "alt.hidden", "misc.*", "alt.*,misc.*"):
            compare(limited, "limited", wildmat, since)
        local = cut.astimezone()
        second = datetime.timedelta(seconds=1)
        for when in (cut.strftime("%y%m%d %H%M%S GMT"), local.strftime("%Y%m%d %H%M%S"),
                     local.strftime("%y%m%d %H%M%S"), cut.strftime("%Y%m%d %H%M%S"),
                     cut.strftime("%Y%m%d %H%M%S gmt"), "19700101 000000 GMT", "19700101 000000",
                     "19691231 235959 GMT", "991231 235959 GMT", "700101 000000 GMT",
                     "690101 000000 GMT", "19000101 000000 GMT", "18991231 000000 GMT",
                     edge.strftime("%Y%m%d %H%M%S GMT"), (edge + second).strftime("%Y%m%d %H%M%S GMT"),
                     (cut + datetime.timedelta(days=1)).strftime("%Y%m%d %H%M%S GMT"),
                     (cut + datetime.timedelta(days=366)).strftime("%y%m%d %H%M%S GMT"), "20991231 000000 GMT",
                     "20261216 235960 GMT", "20261216 235961 GMT", "20261216 240000 GMT", "20261216 126000 GMT",
                     "20261316 000000 GMT", "20260229 000000 GMT", "20240229 000000 GMT", "20261200 000000 GMT",
                     "2026121 000000 GMT", "20261216 0000 GMT", "2026-12-16 000000", "20261216 00:00:00",
                     "yesterday 000000", "20261216 000000 UTC", "20261216 000000 +0100", "20261216 000000 GMT extra",
                     "20261216", ""):
            compare(everyone, "all", "comp.*", when)
        compare(everyone, "all", "", "")
        compare(everyone, "all", "[", "yesterday 000000")
        print("INN without N in access:", ask(theirs_denied, "NEWNEWS * " + since))
        for identifier in ("cancelled", "cancel-request", "cross-hidden"):
            print(identifier, *(ask(conn, f"STAT <{identifier}@example.test>")[0] for conn in everyone))
        # INN alone: the article is gone from the spool, its overview is not.
        news("sm", "-r", news("grephistory", "<new-c@example.test>").strip())
        print("INN after sm -r of new-c:", ask(theirs, "NEWNEWS comp.lang.c " + since))


def main():
    ROOT.mkdir()
    print(run("dpkg-query", "-W", "inn2").strip(), "in", time.strftime("%Z"))
    install_gonn()
    configure_inn()
    innd = ("runuser", "-u", "news", "--", "innd", "-d", "-u", "-4", "127.0.0.1", "-P", str(INN_PORT))
    nnrpd = ("runuser", "-u", "news", "--", "nnrpd", "-D", "-f", "-4", "127.0.0.1", "-p", str(NNRPD_PORT))
    try:
        with daemon("gonn", str(GONN), "--site", str(SITE), "serve", cwd=INSTALL):
            wait_for("gonn", lambda: listening(GONN_TLS_PORT))
            configure_gonn()
            with daemon("innd", *innd), daemon("nnrpd", *nnrpd):
                for port in (INN_PORT, NNRPD_PORT, READER_PORT):
                    wait_for(f"port {port}", lambda: listening(port))
                checkpoint()
    except Exception:
        for log in ROOT.glob("*.log"):
            print(log.name, *log.read_text(errors="replace").splitlines()[-25:], sep="\n")
        raise


main()
