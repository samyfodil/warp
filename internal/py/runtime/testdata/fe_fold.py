import math, sys, warnings

warnings.simplefilter("ignore")


def show(*xs):
    print(*[(repr(x), type(x).__name__) for x in xs])


show(-1, +1, ~1, -1.5, +2.5, -0.0, +0.0, -(-0.0), -1j, +1j, 1 + 2j, 1 - 2j, 2j * 3, 1.5 * 2j, -True, +True, ~True if False else 0)
show(not 1, not 0, not "", not "a", not (), not (1,), not None, not 0.0, not float("nan"), not 1e999, not ..., not 0j)
show(1 + 2, 7 - 10, 6 * 7, 7 / 2, 8 / 2, 7 // 2, -7 // 2, 7 // -2, -7 // -2, 7 % 3, -7 % 3, 7 % -3, -7 % -3)
show(2 ** 10, 2 ** 64, 2 ** 100, 2 ** 127, 2 ** 128, (-2) ** 63, 0 ** 0, 0 ** 5, 5 ** 0, 3 ** 40, 3 ** 80, 10 ** 38, 10 ** 39)
show(1 << 10, 1 << 127, 1 << 128, 0 << 10 ** 6, 5 << 0, -5 >> 1, 5 >> 100, -5 >> 100, 1 << 64, 3 << 100)
show(12 | 3, 12 ^ 5, 12 & 6, True | False, True & True, True ^ True, True + True, True * 5, 5 | True)
show(2 ** 63 * 2 ** 63, 2 ** 64 * 2 ** 64, 2 ** 64 * 2 ** 63, 99999999999999999999 * 99999999999999999999)
show(1 / 3, 0 / -5, -0 / 5, 10 ** 30 / 10 ** 10, 1 / 3e0, 1e308 * 10, -1e308 * 10, 1e308 + 1e308, 0.1 + 0.2, 1.5 - 0.5, 2.5 * 4, 1.0 / 3)
show(1 + 1.5, 1.5 + 1, True + 1.5, 10 ** 20 + 1.5, 2 ** 1000 * 1.0 if False else 0)
show(1e999 - 1e999 != 0, 1e999 * 0 != 0)
show(1 + 2j, 1.5 + 2j, 2j + 1, 2j - 1, 1 - 2j, (1 + 2j) * (3 - 1j), 1j * 1j, 2 * 1j, 2.5 * 1j, (1 + 2j) * 3, 1j - 1j, -1j * 0)
show("" * 2 ** 62, b"" * 2 ** 62, () * 2 ** 62, 2 ** 62 * "", "" * -2 ** 62)
show("a" + "b", "ab" * 3, 3 * "ab", "ab" * 0, "ab" * -1, "" * 5, "é" + "ü", "é" * 2, "x" * 4096, "x" * 4097 == "x" * 4097)
show(b"a" + b"b", b"ab" * 3, 3 * b"ab", b"ab" * 0, b"" * 9, b"\xff" + b"\x00")
show((1, 2) + (3,), (1, 2) * 2, 2 * (1, 2), (1,) * 0, () * 5, (1, 2) + (), (1, (2, 3)) + ((4,),))
show((1,) * 256, len((1,) * 257), len((1, 2) * 128), len((1, 2) * 129), len(((1, 2),) * 100), len(((1, 2),) * 400))
show("abc"[0], "abc"[-1], "abc"[1], b"abc"[0], b"abc"[-1], (1, 2, 3)[1], (1, 2, 3)[-3], ("a", (1, 2))[1], "héllo"[1], "abc"[True])
show(__debug__, not __debug__, __debug__ + 1)
show((), (1,), (1, 2), (1, "a", None, 2.5, 3j, b"x", (4, 5), ...), (1 + 1, -1, 2 ** 3, "a" + "b"))
t1, t2, n1, n2, e1, e2 = (1, 2), (1, 2), (1, 2, (3, 4)), (1, 2, (3, 4)), (), ()
show(t1 is t2, n1 is n2, e1 is e2)

for expr in ("1/0", "1//0", "1%0", "1.0/0", "0.0/0", "'a'+1", "1+'a'", "'a'*1.5", "(1,)+[1]", "-'a'", "~1.5", "~'a'", "2**-1",
             "1<<-1", "1>>-1", "'abc'[3]", "'abc'[-4]", "(1,2)[2]", "b'a'[1]", "1[0]", "'a'['b']", "'%s'%'a'", "'%d'%(1,)", "-b'a'",
             "(1,2)[0.5]", "None+1", "...+1", "[1]+[2]", "{1}-{1}", "1@2", "0**-1", "0.0**-1", "1e308*1e308", "2**1000/2**1000",
             "10**400/1", "''*2**70", "()*2**70", "b''*-2**70"):
    try:
        print(expr, "=>", repr(eval(expr)))
    except Exception as e:
        print(expr, "=>", type(e).__name__, e)


def raises():
    r = []
    for f in (lambda: 1 / 0, lambda: 1 // 0, lambda: "a" + 1, lambda: "abc"[5], lambda: -"a", lambda: 2 ** -1, lambda: 1 << -1):
        try:
            r.append(f())
        except Exception as e:
            r.append(type(e).__name__)
    return r


print(raises())


def mem(x):
    return x in (1, 2, 3), x not in [1, 2, 3], x in {1, 2, 3}, x in {1, 2.5, "a", (1, 2)}, x in [x, 1], x in {x}, x in [[1], 2]


for v in (1, 2, 4, 2.5, "a", (1, 2), 1.0, True, [1]):
    try:
        print(repr(v), mem(v))
    except TypeError as e:
        print(repr(v), "TypeError", e)


def fors():
    r = []
    for x in [3, 1, 2]:
        r.append(x)
    for x in (3, 1, 2):
        r.append(x)
    for x in {3, 1, 2}:
        r.append(x)
    for x in {5, 4, 300, 7, 9, 16}:
        r.append(x)
    for x in [r, 1]:
        r.append(type(x).__name__)
        break
    a = 5
    for x in [a, a + 1]:
        r.append(x)
    r.extend(x * 2 for x in [1, 2, 3])
    r.extend([x for x in {10, 20, 30}])
    r.append(sorted({x for x in [1, 2, 2]}))
    return r


print(fors())


def sizes():
    a = [1, 2]
    b = [1, 2]
    return a is b, a == b


print(sizes())
d = {1: "x", (1, 2): "y"}
print(d[1], d[(1, 2)], d[1,2])


def default(x=(1, 2), y=-1, z=1 + 2):
    return x, y, z


print(default())

if 1 + 1:
    print("yes")
if 2 - 2:
    print("no")
else:
    print("else")
while 3 - 3:
    print("never")
print([1, 2][0], [1, 2, 3][-1], ("a" "b"), "a" "b" + "c")
print((1, 2) == (1, 2), (1, 2) < (1, 3), {1, 2} == {2, 1}, frozenset({1}) == {1})
x = 7
print(x + 1 + 2, 1 + 2 + x, x * (2 + 3), -x, - -x, not x, (1, x), (1, 2) + (x,))
print(1 if 5 - 5 else 2, 3 if not (1, 2) else 4, 5 or 6, 0 or 6, 7 and 8)
