import fcntl, os, socket, struct, tempfile, array, threading, time, sys

r, w = os.pipe()
print(fcntl.fcntl(r, fcntl.F_GETFD) & fcntl.FD_CLOEXEC, os.get_inheritable(r))
fcntl.fcntl(r, fcntl.F_SETFD, 0)
print(fcntl.fcntl(r, fcntl.F_GETFD), os.get_inheritable(r))
fcntl.fcntl(r, fcntl.F_SETFD, fcntl.FD_CLOEXEC)
print(os.get_inheritable(r))
fl = fcntl.fcntl(r, fcntl.F_GETFL)
print(fl & os.O_NONBLOCK, fl & os.O_ACCMODE == os.O_RDONLY, fcntl.fcntl(w, fcntl.F_GETFL) & os.O_ACCMODE == os.O_WRONLY)
fcntl.fcntl(r, fcntl.F_SETFL, fl | os.O_NONBLOCK)
print(os.get_blocking(r), fcntl.fcntl(r, fcntl.F_GETFL) & os.O_NONBLOCK != 0)
try:
    os.read(r, 1)
except BlockingIOError as e:
    print("read", type(e).__name__)
os.set_blocking(r, True)
print(fcntl.fcntl(r, fcntl.F_GETFL) & os.O_NONBLOCK)
d = fcntl.fcntl(r, fcntl.F_DUPFD, 50)
print(d >= 50, os.get_inheritable(d))
d2 = fcntl.fcntl(r, fcntl.F_DUPFD_CLOEXEC, 0)
print(os.get_inheritable(d2))
os.write(w, b"hi")
print(os.read(d, 2))
os.set_blocking(d, False)
print(os.get_blocking(r))
os.set_blocking(d, True)
for fd in (d, d2):
    os.close(fd)

a, b = socket.socketpair()
print(fcntl.fcntl(a, fcntl.F_GETFL) & os.O_NONBLOCK)
a.settimeout(2)
print(fcntl.fcntl(a, fcntl.F_GETFL) & os.O_NONBLOCK != 0)
a.settimeout(None)
fcntl.fcntl(a, fcntl.F_SETFL, os.O_NONBLOCK)
try:
    a.recv(1)
except BlockingIOError as e:
    print("recv", type(e).__name__)
print(a.getblocking(), a.gettimeout())
fcntl.fcntl(a, fcntl.F_SETFL, 0)
b.send(b"x")
print(a.recv(1))
a.close(); b.close()

for args in [(r, fcntl.F_GETFD, 1.5), (r, fcntl.F_GETFD, bytearray(4)), (r, "x"), (-1, 1), (r, fcntl.F_GETFL, "x" * 1025), ()]:
    try:
        print(fcntl.fcntl(*args))
    except Exception as e:
        print(type(e).__name__, e)
try:
    fcntl.fcntl(r, 999999)
except OSError as e:
    print("unknown command", type(e).__name__)
for args in [(r, termios_req := 0x541B if sys.platform == "linux" else 0x4004667f, 1.5), (r, termios_req, "x" * 1025)]:
    try:
        print(fcntl.ioctl(*args))
    except Exception as e:
        print(type(e).__name__, e)
buf = array.array("i", [0])
os.write(w, b"abc")
print(fcntl.ioctl(r, termios_req, buf, True), buf[0])
print(struct.unpack("i", fcntl.ioctl(r, termios_req, b"\0\0\0\0")))
os.read(r, 3)
try:
    fcntl.lockf(r, 0)
except ValueError as e:
    print(e)
try:
    fcntl.flock("x", 0)
except TypeError as e:
    print(e)

f = tempfile.TemporaryFile()
fcntl.flock(f, fcntl.LOCK_EX)
fcntl.flock(f.fileno(), fcntl.LOCK_UN)
fcntl.lockf(f, fcntl.LOCK_EX | fcntl.LOCK_NB, 10, 0, 0)
fcntl.lockf(f, fcntl.LOCK_UN, 10)
if sys.platform == "linux":
    lk = struct.pack("hhqqi4x", fcntl.F_WRLCK, 0, 0, 0, 0)
else:
    lk = struct.pack("qqihh", 0, 0, 0, fcntl.F_WRLCK, 0)
print(len(fcntl.fcntl(f, fcntl.F_SETLK, lk)) == len(lk))
f.close()

path = tempfile.mktemp()
with open(path, "w"):
    pass
f1 = open(path)
f2 = open(path)
fcntl.flock(f1, fcntl.LOCK_EX)
try:
    fcntl.flock(f2, fcntl.LOCK_EX | fcntl.LOCK_NB)
except BlockingIOError as e:
    print("busy", type(e).__name__)
got = []
def waiter():
    fcntl.flock(f2, fcntl.LOCK_EX)
    got.append(time.monotonic())
    fcntl.flock(f2, fcntl.LOCK_UN)
t = threading.Thread(target=waiter)
t.start()
time.sleep(0.2)
released = time.monotonic()
fcntl.flock(f1, fcntl.LOCK_UN)
t.join(5)
print("waited", len(got) == 1 and got[0] >= released)
f1.close(); f2.close()
os.unlink(path)
os.close(r); os.close(w)
print(fcntl.LOCK_SH, fcntl.LOCK_EX, fcntl.LOCK_NB, fcntl.LOCK_UN)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
