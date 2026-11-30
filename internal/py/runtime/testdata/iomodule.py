# The native _io module against CPython 3.12 (docs/56 §7.63).
import io, sys, os
print(sys.stdout, sys.stdin, sys.stderr.errors, sys.stdout.line_buffering)
b = io.BytesIO(b"abc\ndef")
print(b.readline(), b.read(), b.getvalue(), b.tell(), b.seek(10), b.write(b"x"), b.getvalue())
m = b.getbuffer(); 
try: b.write(b"more" * 10)
except BufferError as e: print("BufferError", e)
del m
s = io.StringIO("x\r\ny", newline=None); print(repr(s.read()), repr(s.newlines), s.tell())
s2 = io.StringIO(newline=""); s2.write("a\r\nb\rc\n"); s2.seek(0); print([s2.readline() for _ in range(4)])
import tempfile
d = tempfile.mkdtemp()
p = os.path.join(d, "io1.tmp")
with open(p, "w", encoding="utf-8") as f:
    f.write("héllo\nworld\n")
    print(f.mode, f.encoding, f.buffer.mode, f.buffer.raw.mode, f.closed)
print(f.closed)
with open(p, encoding="utf-8") as f:
    a = f.readline(); t = f.tell(); rest = f.read()
    print(repr(a), t, repr(rest))
    f.seek(t); print(repr(f.read(3)))
    f.seek(0, 2); print(f.tell())
with open(p, "rb") as f:
    print(f.read(3), f.peek(2)[:2], f.tell(), f.read1(2), f.readline(), list(f))
with open(p, "r+b") as f:
    f.seek(0); f.write(b"H"); f.seek(0); print(f.read())
with open(p, "a") as f:
    f.write("more\n")
print(open(p).read().splitlines())
os.remove(p); os.rmdir(d)
import contextlib
buf = io.StringIO()
with contextlib.redirect_stdout(buf): print("captured", 1, sep="-")
print(repr(buf.getvalue()))
print(isinstance(sys.stdout, io.TextIOBase), issubclass(io.FileIO, io.RawIOBase), io.DEFAULT_BUFFER_SIZE)
try: open(p)
except FileNotFoundError as e: print(type(e).__name__, e.errno)
try: io.StringIO().write(1)
except TypeError as e: print(e)
try: open(p, "rw")
except ValueError as e: print(e)
class R(io.RawIOBase):
    def readinto(self, b):
        b[:2] = b"hi"
        return 2
    def readable(self): return True
print(io.BufferedReader(R()).read(5))
w = io.TextIOWrapper(io.BytesIO(), encoding="utf-16")
w.write("hé"); w.flush(); print(w.buffer.getvalue())
d = io.IncrementalNewlineDecoder(None, translate=True)
print(repr(d.decode("a\r")), repr(d.decode("\nb", final=True)), d.newlines)
t = io.TextIOWrapper(io.BytesIO("ab\ncd\né\n".encode()), encoding="utf-8")
print(t.readline(), t.tell(), next(t), [l for l in t])
t = io.TextIOWrapper(io.BytesIO(b"x\xc3\xa9y\nz"), encoding="utf-8", newline="")
t.read(2); pos = t.tell(); print(repr(t.read()), t.seek(pos) == pos, repr(t.read(1)))
print(io.open is open, io.text_encoding(None), io.text_encoding("ascii"))
import pickle
print(pickle.loads(pickle.dumps(io.BytesIO(b"pk"))).getvalue(), pickle.loads(pickle.dumps(io.StringIO("ps"))).getvalue())


def total(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(total(10))
