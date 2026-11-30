import io, os, sys, threading, tempfile, gzip, zipfile, tarfile, configparser, optparse, mimetypes, tomllib, socketserver
import warnings
with warnings.catch_warnings():
    warnings.simplefilter('ignore', DeprecationWarning)
    import cgitb
import http.server, http.client, urllib.request, urllib.error, email, email.message, email.policy, email.utils, pydoc
from email.parser import BytesParser

class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        body = ("path=" + self.path).encode()
        self.send_response(200)
        self.send_header("Content-Type", "text/plain")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def do_POST(self):
        n = int(self.headers["Content-Length"])
        data = self.rfile.read(n)
        self.send_response(201)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data[::-1])
    def log_message(self, *a):
        pass

srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), H)
port = srv.server_address[1]
t = threading.Thread(target=srv.serve_forever, daemon=True)
t.start()
c = http.client.HTTPConnection("127.0.0.1", port, timeout=60)
c.request("GET", "/x?y=1")
r = c.getresponse()
print(r.status, r.reason, r.getheader("Content-Type"), r.read())
c.request("POST", "/p", body=b"abcdef", headers={"Content-Type": "application/octet-stream"})
r = c.getresponse()
print(r.status, r.read())
c.close()
with urllib.request.urlopen(f"http://127.0.0.1:{port}/via-urllib", timeout=60) as resp:
    print(resp.status, resp.read())
try:
    urllib.request.urlopen(f"http://127.0.0.1:{port}/", data=b"", timeout=60).read()
except urllib.error.HTTPError as e:
    print("HTTPError", e.code)
srv.shutdown()
srv.server_close()

class Echo(socketserver.StreamRequestHandler):
    def handle(self):
        self.wfile.write(self.rfile.readline().upper())
with socketserver.TCPServer(("127.0.0.1", 0), Echo) as ss:
    th = threading.Thread(target=ss.handle_request)
    th.start()
    import socket
    with socket.create_connection(ss.server_address) as s:
        s.sendall(b"echo me\n")
        print(s.makefile("rb").readline())
    th.join()

m = email.message.EmailMessage()
m["From"] = "a@example.com"
m["To"] = "b@example.com"
m["Subject"] = "héllo"
m.set_content("body text\n")
m.add_attachment(b"\x00\x01binary", maintype="application", subtype="octet-stream", filename="x.bin")
raw = m.as_bytes(policy=email.policy.SMTP)
p = BytesParser(policy=email.policy.default).parsebytes(raw)
print(p["Subject"], p.get_content_type(), [part.get_filename() for part in p.iter_attachments()])
print(email.utils.parseaddr("Name <n@x.org>"), email.utils.formatdate(0, usegmt=True))

d = tempfile.mkdtemp()
zp = os.path.join(d, "a.zip")
with zipfile.ZipFile(zp, "w", zipfile.ZIP_DEFLATED) as z:
    z.writestr("hello.txt", "hello zip" * 10)
    z.writestr("dir/b.txt", b"bee")
with zipfile.ZipFile(zp) as z:
    print(sorted(z.namelist()), z.read("hello.txt")[:9], z.testzip())
gz = gzip.compress(b"gzip data " * 20, mtime=0)
print(len(gzip.decompress(gz)), gzip.decompress(gz)[:9])
tp = os.path.join(d, "a.tar.gz")
with tarfile.open(tp, "w:gz") as tf:
    ti = tarfile.TarInfo("f.txt")
    data = b"tar contents"
    ti.size = len(data)
    ti.mtime = 0
    tf.addfile(ti, io.BytesIO(data))
with tarfile.open(tp) as tf:
    print(tf.getnames(), tf.extractfile("f.txt").read())

cp = configparser.ConfigParser()
cp.read_string("[s]\na = 1\nb = %(a)s2\n[t]\nx=y\n")
print(cp.sections(), cp["s"]["b"], cp.getint("s", "a"))
op = optparse.OptionParser(prog="p")
op.add_option("-n", type="int", dest="n")
opts, rest = op.parse_args(["-n", "5", "rest"])
print(opts.n, rest)
print(mimetypes.guess_type("a.html"), mimetypes.guess_extension("application/json"))
print(tomllib.loads('a = 1\n[t]\nb = "x"\nc = [1, 2]\n'))
print(pydoc.getdoc(zipfile.ZipFile.read).splitlines()[0])


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
