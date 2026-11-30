# preadv2 and pwritev2 flags, offset -1 as the descriptor's position, and os.pipe2.
import errno
import os
import tempfile


def t(f):
    try:
        print(repr(f()))
    except Exception as e:
        print(type(e).__name__, e)


print(os.RWF_APPEND, os.RWF_DSYNC, os.RWF_HIPRI, os.RWF_NOWAIT, os.RWF_SYNC)
fd, path = tempfile.mkstemp()
t(lambda: os.pwritev(fd, [b"hello", b" world"], 0, os.RWF_SYNC))
x = [bytearray(3), bytearray(10)]
t(lambda: os.preadv(fd, x, 0, 0))
print(x)
os.lseek(fd, 6, os.SEEK_SET)
t(lambda: os.preadv(fd, x, -1))
print(x)
t(lambda: os.lseek(fd, 0, os.SEEK_CUR))
t(lambda: os.pwritev(fd, [b"!"], -1, os.RWF_APPEND))
with open(path, "rb") as f:
    print(f.read())
try:
    os.preadv(fd, x, 0, 1 << 20)
except OSError as e:
    print(e.errno == errno.EOPNOTSUPP)
os.close(fd)
os.unlink(path)

r, w = os.pipe2(os.O_NONBLOCK)
print(os.get_blocking(r), os.get_blocking(w), os.get_inheritable(r), os.get_inheritable(w))
t(lambda: os.read(r, 1))
t(lambda: os.readv(r, [bytearray(1)]))
os.close(r)
os.close(w)
r, w = os.pipe2(0)
print(os.get_blocking(r), os.get_inheritable(r), os.get_inheritable(w))
os.close(r)
os.close(w)
r, w = os.pipe2(os.O_CLOEXEC)
print(os.get_inheritable(r), os.get_inheritable(w))
os.close(r)
os.close(w)
r, w = os.pipe2(os.O_DIRECT)
os.write(w, b"ab")
os.write(w, b"cd")
print(os.read(r, 10), os.read(r, 10))
os.close(r)
os.close(w)
r, w = os.pipe()
t(lambda: os.readv(r, []))
t(lambda: os.writev(w, []))
os.close(r)
os.close(w)
t(lambda: os.pipe2(1 << 29))
t(lambda: os.pipe2())
t(lambda: os.pipe2(flags=0))
t(lambda: os.pipe2("0"))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
