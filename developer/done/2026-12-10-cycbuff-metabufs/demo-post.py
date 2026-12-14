"""Post COUNT articles of about SIZE bytes to local.test over the reader's implicit TLS port."""
import socket, ssl, sys, uuid

host, port = "127.0.0.1", 1563
first, count, size = int(sys.argv[1]), int(sys.argv[2]), int(sys.argv[3]) if len(sys.argv) > 3 else 2000
ctx = ssl.create_default_context()
ctx.check_hostname = False
ctx.verify_mode = ssl.CERT_NONE  # demo site uses a self-signed localhost certificate
conn = ctx.wrap_socket(socket.create_connection((host, port)), server_hostname="localhost")
f = conn.makefile("rwb")

def cmd(line):
    if line is not None:
        f.write(line.encode() + b"\r\n"); f.flush()
    reply = f.readline().decode().rstrip()
    return reply

print(cmd(None))
print(cmd("AUTHINFO USER demo")); print(cmd("AUTHINFO PASS demo-pass"))
for n in range(first, first + count):
    r = cmd("POST")
    if not r.startswith("340"):
        sys.exit(r)
    body = ("line %d of a demo article\r\n" % n) * (size // 30)
    msg = ("From: demo <demo@example.invalid>\r\nNewsgroups: local.test\r\nSubject: demo %d\r\n"
           "Message-ID: <demo-%d-%s@example.invalid>\r\n\r\n%s.\r\n") % (n, n, uuid.uuid4().hex[:8], body)
    f.write(msg.encode()); f.flush()
    r = f.readline().decode().rstrip()
    print("article", n, r)
cmd("QUIT")
