# preadv and pwritev take no flags on macOS, which has no preadv2.
import os
import tempfile


def t(f):
    try:
        print(repr(f()))
    except Exception as e:
        print(type(e).__name__, e)


fd, path = tempfile.mkstemp()
t(lambda: os.pwritev(fd, [b"hello"], 0))
t(lambda: os.preadv(fd, [bytearray(2)], 0, 1))
t(lambda: os.pwritev(fd, [b"x"], 0, 1))
t(lambda: os.preadv(fd, 5, 0, 1))
t(lambda: os.preadv(fd, [bytearray(2)], -1))
t(lambda: hasattr(os, "pipe2"))
os.close(fd)
os.unlink(path)
r, w = os.pipe()
t(lambda: os.readv(r, []))
t(lambda: os.writev(w, []))
os.close(r)
os.close(w)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
