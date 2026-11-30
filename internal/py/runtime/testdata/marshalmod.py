def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))
import marshal, io
vals = [None, True, False, Ellipsis, StopIteration, 0, -1, 2**31 - 1, 2**31, -2**63, 2**100, 1.5, -0.0, float("inf"), 1+2j,
        "", "abc", "é€", "\udc80", b"\x00\xff", (1, 2), (), [1, [2]], {"a": 1, 2: (3,)}, {1, 2}, frozenset({3}), "a" * 300, tuple(range(300))]
for v in vals:
    b = marshal.dumps(v)
    w = marshal.loads(b)
    print(repr(w) == repr(v) or (v != v), type(w).__name__)
print(marshal.dumps(1), marshal.dumps(2**40), marshal.dumps(1.5), marshal.dumps("ab"), marshal.dumps((1, "x")), marshal.dumps({"k": None}))
f = io.BytesIO()
marshal.dump([1, 2], f); marshal.dump("x", f)
f.seek(0)
print(marshal.load(f), marshal.load(f))
for bad in [b"", b"i\x00", b"\x99", b"r\x05\x00\x00\x00"]:
    try:
        marshal.loads(bad)
    except (EOFError, ValueError) as e:
        print(type(e).__name__, e)
try:
    marshal.dumps(object())
except ValueError as e:
    print("ValueError", e)
print(marshal.version)
