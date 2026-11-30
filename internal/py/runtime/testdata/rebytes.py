import re

def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))
print(re.findall(rb"\w+", b"abc d\xe9f 12"), re.sub(rb"(a)(b)?", rb"[\1\2]", b"xaby a"), re.split(rb"\s", b"a b\tc"))
m = re.search(rb"(?P<x>\d+)", bytearray(b"ab123"))
print(m.group(), m["x"], m.span(), m.groupdict())
print(re.compile(rb"a.c", re.I).pattern, re.compile(rb"x").flags, re.compile("x").flags)
for f in [lambda: re.search(rb"a", "a"), lambda: re.search("a", b"a"), lambda: re.compile(rb"a", re.U), lambda: re.compile("a", re.L)]:
    try:
        f()
    except (TypeError, ValueError) as e:
        print(type(e).__name__, e)
print(re.escape(b"a.b"), re.fullmatch(rb"[\x80-\xff]+", b"\xe9\xff") is not None, re.sub(rb"x", lambda m: b"YY", b"axbx"))
