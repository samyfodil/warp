import sys, traceback

def tb(fn):
    try:
        fn()
    except BaseException as e:
        f = traceback.extract_tb(e.__traceback__)[-1]
        return f"{type(e).__name__}: {e} @{f.lineno} {f.name}"
    return "no error"

class B:
    def __init__(self, name, v):
        self.name, self.v = name, v
    def __bool__(self):
        print("bool", self.name)
        return self.v

class R:
    def __init__(self, n): self.n = n
    def __lt__(self, o):
        print("lt", self.n, o.n)
        return B(f"{self.n}<{o.n}", self.n < o.n)

def walrus_chain():
    x = 1
    out = []
    if x < (x := 5):
        out.append("a")
    b = 3
    if 1 < b < (b := 0):
        out.append("b")
    else:
        out.append(("nb", b))
    c = 3
    out.append(1 < c < (c := 0))
    y = 1
    while y < (y := y + 1) < 5:
        out.append(y)
    return out
print(walrus_chain())

def walrus_ops():
    x = 1
    a = x + (x := 5)
    xs = [1, 2]
    b = xs[(xs := [7, 8, 9])[2] - 8]
    y = 1
    c = y < (y := 5)
    z = 2
    d = [w for w in (1, 2, 3) if z < (z := w)]
    v = 1
    e = v + (lambda v=0: (v := 9))()
    return a, b, c, d, e
print(walrus_ops())

def frozen_mixed():
    out = []
    for x in {1, True, 1.0}:
        out.append(x)
    out.append(2 in {2.0, 3, 4})
    out.append(True in {1, 2.5, 3j})
    out.append([x for x in {0, False, 0.0, -0.0, 0j}])
    out.append((5, 1.0) in {(5, 1), 2, 3})
    return out
print(frozen_mixed())
print(tb(lambda: 1.0 // 0), tb(lambda: 1.0 % 0), tb(lambda: 1 % 0), tb(lambda: 1 // 0))

def rich():
    a, b, c = R(1), R(2), R(3)
    if a < b < c:
        print("chain true")
    if not (a < b < c):
        print("x")
    else:
        print("not false")
    if c < b < a:
        print("x")
    assert a < b < c
    while a < b < c:
        break
    print([1 for _ in (1,) if a < b < c])
rich()

def bools():
    t, f = B("t", True), B("f", False)
    if t and f or t:
        print("1")
    if not (f or f) and t:
        print("2")
    if (f and t) or (t and f) or not t:
        print("x")
    else:
        print("3")
    x = 0
    while x < 2 and (t or f):
        x += 1
    print(x)
    print("ifexp", "y" if f or t else "n")
    try:
        assert f or (t and f), "msg"
    except AssertionError as e:
        print("assert", e)
bools()

def unbound():
    def g1(v):
        if (a := v) or (b := 2):
            return b
    def g2(v):
        if (a := v) and (b := 1):
            pass
        else:
            return b
    def g3():
        if not ((a := 1) and (b := 0)):
            return b
    print(tb(lambda: g1(1)), tb(lambda: g2(0)), g1(0), g3())
unbound()

def lines():
    t = B("t", True)
    class Bad:
        def __bool__(self): raise ValueError("bad")
    bad = Bad()
    def f1():
        if (t and
                bad):
            pass
    def f2():
        while (t
               and not
               bad):
            pass
    def f3():
        return [1 for x in (1,)
                if t
                if bad]
    def f4():
        if (1 <
              2 <
              bad):
            pass
    def f5():
        assert (t and
                bad)
    def f6():
        x = (1 if t and
             bad else 2)
    for f in (f1, f2, f3, f4, f5, f6):
        print(tb(f))
lines()

def contains():
    log = []
    def f(v):
        log.append(v)
        return v
    print(2 in [f(1), f(2)], 3 not in [f(3)], f(4) in {f(5), f(4)}, log)
    class C:
        def __contains__(self, x):
            print("contains", x)
            return [x]
    c = C()
    if 1 in c:
        print("in c")
    if 0 not in c:
        print("x")
    else:
        print("not in c false")
    print(1 in c, 0 not in c)
    print(tb(lambda: [] in {1, 2, 3}), tb(lambda: 1 in {1, 2, []}))
    print(1 in [1] == True, 1 in [1] in [[1], True])
contains()

def iters():
    print([x for x in {1, True, 1.0}], [x for x in {-0.0, 0.0}], [x for x in {0.0, -0.0}])
    for x in {3, 1, 2, 100, 33, 17, -5}:
        print(x, end=" ")
    print()
    print(list(x for x in [1, 2]), {x for x in [3, 3]}, {x: 1 for x in (1, 2)})
    print([(a, b) for a in [1, 2] for b in {4, 5}])
    s = 0
    for i in [1, 2, 3]:
        s += i
    print(s, [x for x in [] if x])
iters()

async def ag():
    try:
        async for x in [1, 2]:
            pass
    except TypeError as e:
        print("asyncfor", e)
    try:
        print([x async for x in [1, 2]])
    except TypeError as e:
        print("asynccomp", e)
co = ag()
try:
    co.send(None)
except StopIteration:
    pass

def swaps():
    xs = [0, 0, 0]
    i = 0
    i, xs[i] = 1, 5
    print(i, xs)
    xs[i], i = 7, 2
    print(i, xs)
    a = 0
    try:
        a, b = 10, 1 / 0
    except ZeroDivisionError:
        print("a", a)
    d = {}
    try:
        d["x"], d[[]] = 1, 2
    except TypeError as e:
        print(d, e)
    class S:
        def __setattr__(self, k, v):
            print("set", k, v)
    s = S()
    s.p, s.q, s.r = 1, 2, 3
    a, a = 1, 2
    print(a)
    a, b = (a := 5), a
    print(a, b)
    def gen():
        x, y = (yield 1), (yield 2)
        yield x, y
    g = gen()
    print(next(g), g.send("X"), g.send("Y"))
    (p, q), r = (1, 2), 3
    print(p, q, r)
    print(tb(lambda: exec("(p, q), r = 1, 2")))
swaps()
