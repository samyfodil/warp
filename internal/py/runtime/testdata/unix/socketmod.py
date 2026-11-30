import socket, _socket, os, sys, threading, errno, array, tempfile

print(socket.socket is socket.SocketType, issubclass(socket.socket, _socket.socket))
print(socket.error is OSError, socket.timeout is TimeoutError, issubclass(socket.gaierror, OSError))
print(socket.gaierror.__module__, socket.herror.__name__)
print(socket.AF_INET, socket.SOCK_STREAM, socket.AF_UNIX)
print(repr(socket.AF_INET), repr(socket.SOCK_DGRAM))

a, b = socket.socketpair()
print(a.family == socket.AF_UNIX, a.type == socket.SOCK_STREAM, a.proto)
a.sendall(b"hello")
print(b.recv(10))
b.send(b"world!")
buf = bytearray(4)
print(a.recv_into(buf), buf)
print(a.recv(10))
print(a.gettimeout(), a.getblocking())
a.settimeout(0.05)
print(a.gettimeout(), a.getblocking())
try:
    a.recv(1)
except TimeoutError as e:
    print("timeout", e)
a.setblocking(False)
print(a.gettimeout(), a.getblocking())
try:
    a.recv(1)
except BlockingIOError as e:
    print("blocking", e.errno == errno.EAGAIN)
a.setblocking(True)
print(a.gettimeout())

f = b.makefile("rwb", buffering=0)
a.sendall(b"line1\nline2\n")
print(f.readline(), f.readline())
f.close()

# SCM_RIGHTS
r, w = os.pipe()
fds = array.array("i", [r])
a.sendmsg([b"x"], [(socket.SOL_SOCKET, socket.SCM_RIGHTS, fds)])
msg, anc, flags, addr = b.recvmsg(10, socket.CMSG_SPACE(4))
print(msg, flags, len(anc), anc[0][0] == socket.SOL_SOCKET, anc[0][1] == socket.SCM_RIGHTS)
got = array.array("i")
got.frombytes(anc[0][2])
os.write(w, b"via-fd")
print(os.read(got[0], 10))
for fd in (r, w, got[0]):
    os.close(fd)
a.close()
b.close()
print(a.fileno(), repr(a)[:30])
try:
    a.send(b"x")
except OSError as e:
    print(type(e).__name__, e.errno == errno.EBADF)

# TCP echo
srv = socket.create_server(("127.0.0.1", 0))
host, port = srv.getsockname()
print(host, port > 0, srv.family == socket.AF_INET)

seen = []

def echo():
    c, addr = srv.accept()
    with c:
        seen.append((addr[0], c.gettimeout()))
        while True:
            d = c.recv(1024)
            if not d:
                break
            c.sendall(d.upper())

t = threading.Thread(target=echo)
t.start()
with socket.create_connection(("127.0.0.1", port), timeout=5) as c:
    print(c.getpeername() == ("127.0.0.1", port), c.gettimeout())
    c.sendall(b"abc" * 1000)
    c.shutdown(socket.SHUT_WR)
    out = b""
    while True:
        d = c.recv(4096)
        if not d:
            break
        out += d
    print(len(out), out[:6])
t.join()
print(seen)
srv.close()

# connect refused
s = socket.socket()
print(s.connect_ex(("127.0.0.1", port)) == errno.ECONNREFUSED)
s.close()

# UDP
u1 = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
u2 = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
u1.bind(("127.0.0.1", 0))
u2.sendto(b"dgram", u1.getsockname())
data, addr = u1.recvfrom(100)
print(data, addr == u2.getsockname())
buf = bytearray(10)
u1.sendto(b"back", addr)
n, frm = u2.recvfrom_into(buf)
print(n, frm == u1.getsockname(), buf[:4])
u1.close(); u2.close()

# IPv6
s6 = socket.socket(socket.AF_INET6, socket.SOCK_DGRAM)
s6.bind(("::1", 0))
print(s6.getsockname()[0], len(s6.getsockname()))
s6.close()

# AF_UNIX path
d = tempfile.mkdtemp()
path = os.path.join(d, "sock")
us = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
us.bind(path)
us.listen()
print(us.getsockname() == path)
uc = socket.socket(socket.AF_UNIX)
uc.connect(path)
conn, _ = us.accept()
conn.sendall(b"unix")
print(uc.recv(10))
for x in (uc, conn, us):
    x.close()
os.unlink(path)
os.rmdir(d)

# options
s = socket.socket()
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
print(s.getsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR) != 0)
print(len(s.getsockopt(socket.SOL_SOCKET, socket.SO_LINGER, 8)))
print(s.getsockopt(socket.SOL_SOCKET, socket.SO_TYPE) == socket.SOCK_STREAM)
s2 = socket.socket(fileno=s.detach())
print(s.fileno(), s2.family == socket.AF_INET, s2.type == socket.SOCK_STREAM)
s3 = s2.dup()
print(s3.fileno() != s2.fileno())
s2.close(); s3.close()

# module functions
print(socket.htons(1), socket.ntohs(256), socket.htonl(1), socket.ntohl(16777216))
print(socket.inet_aton("1.2.3.4"), socket.inet_aton("127.1"), socket.inet_ntoa(b"\x7f\x00\x00\x01"))
print(socket.inet_pton(socket.AF_INET6, "::1"), socket.inet_ntop(socket.AF_INET6, b"\x20\x01" + b"\x00" * 13 + b"\x01"))
print(socket.inet_ntop(socket.AF_INET6, b"\x00" * 10 + b"\xff\xff\x01\x02\x03\x04"))
for bad in ("1.2.3", "300.1.1.1x", ""):
    try:
        socket.inet_pton(socket.AF_INET, bad)
    except OSError as e:
        print("pton", e)
try:
    socket.inet_aton("x")
except OSError as e:
    print(e)
try:
    socket.htons(-1)
except OverflowError as e:
    print(e)
try:
    socket.htons(1 << 16)
except OverflowError as e:
    print(e)
print(socket.CMSG_LEN(4) > 4, socket.CMSG_SPACE(4) >= socket.CMSG_LEN(4))
print(socket.getdefaulttimeout())
socket.setdefaulttimeout(2.5)
s = socket.socket()
print(socket.getdefaulttimeout(), s.gettimeout())
s.close()
socket.setdefaulttimeout(None)
try:
    socket.setdefaulttimeout(-1)
except ValueError as e:
    print(e)

print(socket.getaddrinfo("127.0.0.1", "80", socket.AF_INET, socket.SOCK_STREAM))
print(socket.getaddrinfo(None, 0, socket.AF_INET, socket.SOCK_STREAM, 0, socket.AI_PASSIVE))
print(socket.getaddrinfo("::1", None, socket.AF_INET6, socket.SOCK_DGRAM)[0][1:])
print(socket.getnameinfo(("127.0.0.1", 80), socket.NI_NUMERICHOST | socket.NI_NUMERICSERV))
try:
    socket.getaddrinfo("127.0.0.1", 1.5)
except OSError as e:
    print(e)
try:
    socket.getaddrinfo(1, 80)
except TypeError as e:
    print(e)
try:
    socket.getaddrinfo("1.2.3.4", "notaservice", flags=socket.AI_NUMERICSERV)
except socket.gaierror as e:
    print(e.errno == socket.EAI_NONAME)
print(socket.gethostbyname("127.0.0.1"))
print(socket.getservbyname("http", "tcp"), socket.getservbyport(22), socket.getprotobyname("udp"))
try:
    socket.getservbyname("nosuchservice")
except OSError as e:
    print(e)
print(socket.gethostname() == os.uname().nodename)
print(socket.if_nametoindex(socket.if_indextoname(1)) == 1, socket.if_nameindex()[0][0] == 1)
try:
    socket.socket(12345)
except OSError as e:
    print(e.errno == errno.EAFNOSUPPORT)

class Sub(socket.socket):
    pass
with Sub() as s:
    print(type(s).__name__, s.type == socket.SOCK_STREAM)

import pickle
s = socket.socket()
for proto in range(6):
    try:
        pickle.dumps(s, proto)
    except TypeError as e:
        print(proto, e)
s.close()
try:
    _socket.socket.foo = 1
except TypeError as e:
    print(e)
print(_socket.socket.__new__.__self__, socket.socket.__new__.__self__)
print(socket.CMSG_LEN(0) <= socket.CMSG_LEN(1), socket.CMSG_SPACE(0) >= socket.CMSG_LEN(0))
for n in (-1, 2**31):
    try:
        socket.CMSG_LEN(n)
    except OverflowError as e:
        print(e)
try:
    socket.if_indextoname(-1)
except OverflowError as e:
    print(e)
try:
    socket.if_indextoname(2**32)
except OverflowError as e:
    print(e)
for bad in ("255.254.253.252", "1:2:3:4:5:6:7:8:9", "::1%1", "1::2::3"):
    try:
        socket.inet_pton(socket.AF_INET6, bad)
    except OSError as e:
        print(e)
s0 = socket.socket()
s1 = socket.socket(fileno=s0.fileno())
s0.close()
try:
    s1.setblocking(False)
except OSError as e:
    print(type(e).__name__, e.errno == errno.EBADF)
s1.detach()
a, b = socket.socketpair()
try:
    a.recv(1, socket.MSG_DONTWAIT)
except BlockingIOError as e:
    print("dontwait", e.errno == errno.EAGAIN)
print(a.gettimeout(), os.get_blocking(a.fileno()))
a.settimeout(1)
print(os.get_blocking(a.fileno()))
fd = a.dup()
print(os.get_blocking(fd.fileno()))
a.setblocking(True)
print(os.get_blocking(fd.fileno()))
for x in (a, b, fd):
    x.close()
for args in [(), (1, 2), ("x",)]:
    try:
        socket.inet_aton(*args)
    except (TypeError, OSError) as e:
        print(type(e).__name__, e)
for args in [(1, "x", 3), ("a",)]:
    try:
        socket.getservbyport(*args)
    except (TypeError, OSError) as e:
        print(type(e).__name__, e)
try:
    socket.gethostbyname("a\0b")
except TypeError as e:
    print(e)
try:
    socket.gethostbyname(5)
except TypeError as e:
    print(e)
try:
    socket.create_connection(("127.0.0.1", 1), all_errors=True)
except ExceptionGroup as eg:
    print(len(eg.exceptions), type(eg.exceptions[0]).__name__)
a, b = socket.socketpair()
for anc in ([(1, 2)], [5], ["abc"], [(1, "x", b"")], [(1, 2, "s")], [b"abc"], [[1, 2**40, b""]]):
    try:
        a.sendmsg([b"x"], anc)
    except Exception as e:
        print(type(e).__name__, e)
a.close(); b.close()


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
