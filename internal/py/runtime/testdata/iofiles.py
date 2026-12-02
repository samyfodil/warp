import io
import os


def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))
d = os.path.join(os.environ.get("TMPDIR", os.environ.get("TEMP", "/tmp")), "warp_files_%d" % os.getpid())
os.mkdir(d)
p = os.path.join(d, "a.txt")
with open(p, "w") as f:
    print(type(f).__name__, f.mode, f.encoding, f.name == p, f.writable(), f.readable())
    print(f.write("héllo\nwörld\n"), f.tell())
    f.writelines(["x\n", "y\r\n", "z"])
with open(p) as f:
    print(repr(f.read()))
with open(p, newline="") as f:
    print([line for line in f])
with open(p, "rb") as f:
    print(type(f).__name__, f.read(3), f.peek(2)[:2], f.read1(4), f.tell(), f.seek(0), f.readline(), f.raw.name == p)
with open(p, "r+") as f:
    f.seek(0, 2)
    f.write("!")
    f.seek(0)
    print(repr(f.readline()), repr(f.readlines()))
with open(p, "a", encoding="latin-1") as f:
    f.write("é")
with open(p, "rb") as f:
    print(f.read()[-3:])
with open(p, encoding="utf-8", errors="replace") as f:
    print(repr(f.read()[-3:]))
with open(p, "wb", buffering=0) as f:
    print(type(f).__name__, f.write(b"\x00\x01binary"), f.fileno() > 2)
with open(p, "rb") as f:
    print(f.read(), f.read(), f.closed)
print(f.closed)
# The messages are _pyio's, CPython's Python io, where the C io words two of them differently.
try:
    f.read()
except ValueError as e:
    print("ValueError")
try:
    open(os.path.join(d, "missing"))
except FileNotFoundError as e:
    print("FNF", e.errno, e.strerror)
try:
    open(p, "rw")
except ValueError as e:
    print("ValueError")
try:
    open(d)
except OSError as e:
    # EISDIR on POSIX; Windows' C runtime refuses to open a directory with EACCES.
    print(type(e).__name__, e.errno)
with open(p + "2", "x", encoding="utf-16") as f:
    pass
with open(p, "w", encoding="utf-16") as f:
    f.write("ab€")
with open(p, "rb") as f:
    print(f.read())
with open(p, encoding="utf-16") as f:
    print(repr(f.read()))
t = io.TextIOWrapper(io.BytesIO(b"line1\r\nline2\rline3\n"), encoding="ascii")
print(t.readlines())
b = io.BufferedReader(io.BytesIO(b"abcdef"), buffer_size=2)
print(b.read(3), b.read())
print(isinstance(open(p, "rb"), io.BufferedIOBase), isinstance(io.StringIO(), io.TextIOBase), isinstance(io.BytesIO(), io.BufferedIOBase), issubclass(io.FileIO, io.RawIOBase))
fd = os.open(p, os.O_RDONLY)
with open(fd, "rb", closefd=True) as f:
    print(len(f.read()))
with open(p, "w") as f:
    f.write("a\nb\n")
print(sum(1 for _ in open(p)))


class Upper(io.RawIOBase):
    def __init__(self, data):
        self.data = data
    def readable(self):
        return True
    def readinto(self, b):
        n = min(len(b), len(self.data))
        b[:n] = self.data[:n].upper()
        self.data = self.data[n:]
        return n


print(io.BufferedReader(Upper(b"shout")).read())
# A file left open at exit, buffered data and all; the null device, which a Windows program can
# leave open while the directory is removed.
w = open(os.devnull, "w")
w.write("unclosed")
for n in os.listdir(d):
    os.unlink(os.path.join(d, n))
os.rmdir(d)
print("done")
