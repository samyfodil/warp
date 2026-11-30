def mix(n):
    t = 0
    for i in range(n):
        t += (i * 13) % 11
    return t


print(mix(80))
import io

s = io.StringIO()
print(s.write("hello "), s.write("wörld\n"), s.tell())
print("line two", 42, sep=", ", file=s)
print(repr(s.getvalue()))
s.seek(0)
print(repr(s.readline()), repr(s.read(4)), repr(s.read()), repr(s.read()), s.tell())
s.seek(6)
s.write("W")
print(repr(s.getvalue()), s.seek(0, 2), s.closed)
r = io.StringIO("a\nbb\n\nccc")
print([line for line in r], repr(r.read()))
r.seek(0)
print(r.readlines(), r.readline() == "")
r.seek(0)
print(repr(r.readline(1)), repr(r.readline(10)))
r.truncate(4)
print(repr(r.getvalue()))
with io.StringIO("ctx") as c:
    print(c.read(), c.closed)
print(c.closed)
try:
    c.read()
except ValueError as e:
    print("ValueError:", e)
try:
    io.StringIO().write(b"x")
except TypeError as e:
    print("TypeError:", e)
b = io.BytesIO(b"\x00ab")
print(b.read(1), b.read(), b.write(b"cd"), b.getvalue(), b.tell())
b.seek(1)
b.write(bytearray(b"Z"))
print(b.getvalue(), b.seek(-1, 2), b.read())
w = io.StringIO()
w.writelines(["x", "y\n", "z"])
print(repr(w.getvalue()), w.readable(), w.isatty())


class Log:
    def __init__(self):
        self.calls = []

    def write(self, s):
        self.calls.append(s)


lg = Log()
print("a", "b", sep="-", end="!", file=lg)
print(lg.calls)
