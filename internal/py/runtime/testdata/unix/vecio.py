# os.readv, writev, preadv and pwritev: buffers of every kind, partial reads, the buffer requests
# iov_setup makes, and argument errors.
import array
import os
import tempfile


def t(f):
    try:
        print(repr(f()))
    except Exception as e:
        print(type(e).__name__, e)


r, w = os.pipe()
t(lambda: os.writev(w, [b"ab", bytearray(b"cd"), memoryview(b"efgh")[1:3], array.array('h', [1])]))
b1, m, a = bytearray(3), memoryview(bytearray(4)), array.array('h', [0, 0])
t(lambda: os.readv(r, [b1, m, a]))
print(b1, bytes(m), a)

os.write(w, b"0123456789")
parts = [bytearray(4), bytearray(4)]
t(lambda: os.readv(r, parts))
print(parts)
t(lambda: os.readv(r, (bytearray(5),)))

t(lambda: os.readv(r, [bytearray(0)]))
t(lambda: os.readv(r, [b"x"]))
t(lambda: os.readv(r, [memoryview(b"x")]))
t(lambda: os.readv(r, {1: 2}))
t(lambda: os.readv(r, 5))
t(lambda: os.readv(r, (bytearray(1), 3)))
t(lambda: os.writev(w, [1]))
t(lambda: os.writev(w, 5))
t(lambda: os.writev(w, iter([b"a"])))
t(lambda: os.readv(r, [memoryview(bytearray(4))[::2]]))
t(lambda: os.writev(w, [memoryview(b"abcd")[::2]]))
t(lambda: os.readv(-1, [bytearray(1)]))
t(lambda: os.writev(-1, [b"x"]))
t(lambda: os.readv(-1, 5))
t(lambda: os.readv(r, [bytearray(1)], 1))
t(lambda: os.readv(fd=r, buffers=[]))
t(lambda: os.writev(w))
t(lambda: os.readv("3", []))

big = bytearray(2)
view = memoryview(big)
t(lambda: big.extend(b"x"))
view.release()


class Seq:
    def __len__(self):
        return 2

    def __getitem__(self, i):
        if i < 2:
            return b"s%d" % i
        raise IndexError


t(lambda: os.writev(w, Seq()))
t(lambda: os.read(r, 10))


class Bad:
    def __len__(self):
        return 2

    def __getitem__(self, i):
        raise KeyError(i)


t(lambda: os.writev(w, Bad()))

held = bytearray(4)
t(lambda: os.writev(w, [b"wxyz"]))
t(lambda: os.readv(r, [held]))
held.extend(b"!")
print(held)

fd, path = tempfile.mkstemp()
t(lambda: os.pwritev(fd, [b"hello", b" world"], 2))
t(lambda: os.preadv(fd, [bytearray(3), bytearray(10)], 0))
x = [bytearray(3), bytearray(10)]
t(lambda: os.preadv(fd, x, 1))
print(x)
t(lambda: os.lseek(fd, 0, os.SEEK_CUR))
t(lambda: os.preadv(fd, x, 100))
t(lambda: os.pwritev(fd, [b"Z"], 0, 0))
with open(path, "rb") as f:
    print(f.read())
t(lambda: os.preadv(fd, x))
t(lambda: os.preadv(fd, x, 0, flags=0))
t(lambda: os.pwritev(fd, [b"Q"], 2 ** 70))
t(lambda: os.preadv(fd, x, "0"))
t(lambda: os.preadv(fd, 5, 0))
t(lambda: os.pwritev(fd, 5, 0))
t(lambda: os.preadv(r, [bytearray(1)], 0))
os.close(fd)
os.unlink(path)
os.close(r)
os.close(w)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
