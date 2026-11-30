# str.find, rfind, index and count search in linear time (a long needle was quadratic), and start and
# end resolve as stringlib's ADJUST_INDICES does: a start past the end or past end finds nothing.
s = "héllo wörld \udc80 héllo"
for sub, args in [("héllo", ()), ("héllo", (1,)), ("ö", ()), ("\udc80", ()), ("", ()), ("", (5, 3)), ("x", ()), ("o", (5, 9)), ("héllo", (-6,)), ("lo", (0, 4)), (s, ()), (s + "a", ())]:
    print(repr(sub), args, s.find(sub, *args), s.rfind(sub, *args), s.count(sub, *args))
try:
    s.index("zz")
except ValueError as e:
    print(e)
N = 100_000
A, B = "a" * N, "b" * N
h = A + A + B + A + A
n = A + B + B + A
print(h.find(n), h.count(n), (h + n).find(n), (h + n).rfind(n), (h + n).count(n))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))

# splitlines breaks at the line boundaries only: a lone surrogate (from surrogateescape) is not one.
s = b"b\xc3\xa1z\xe2\x80\xa8q".decode("ascii", "surrogateescape")
print(ascii(s.splitlines()), ascii("a\x85b c d\x1ce\r\nf".splitlines()), ascii("a\x85b\r\n".splitlines(True)))
print(ascii(("x\udcff\ny".splitlines(keepends=True))))

# An encoding name with a lone surrogate is looked up as UTF-8, which it cannot be.
import codecs
for name in ("utf\ud800", "utf-8\udc80"):
    for f in (lambda: codecs.lookup(name), lambda: "x".encode(name), lambda: b"x".decode(name)):
        try:
            f()
            print("no error")
        except Exception as e:
            print(type(e).__name__)
