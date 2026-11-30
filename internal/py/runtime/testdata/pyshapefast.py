class Wide:
    def __init__(self, n):
        self.a0 = n
        self.a1 = n + 1
        self.a2 = n + 2
        self.a3 = n + 3
        self.a4 = n + 4
        self.a5 = n + 5
        self.a6 = n + 6
        self.a7 = n + 7
        self.a8 = n + 8
        self.a9 = n + 9
        self.a10 = n + 10


def read_ext(o):
    return o.a8 + o.a9 + o.a10 + o.a0


def write_ext(o, v):
    o.a9 = v
    o.a2 = v + 1


class Desc:
    def __get__(self, o, t):
        return "desc"


class Shadow:
    x = 5
    d = Desc()

    def __init__(self, v):
        self.x = v
        self.d = v


def read_shadow(o):
    return o.x, o.d


class Init:
    def __init__(self, a, b):
        self.a = a
        self.b = b
        self.c = a + b

    def total(self):
        return self.a + self.b + self.c


class Sub(Init):
    def __init__(self, a, b):
        super().__init__(a, b)
        self.d = a * b


class Odd:
    def __init__(self, k):
        if k % 2:
            self.p = k
            self.q = k
        else:
            self.q = k
            self.p = k


out = []
ws = [Wide(i) for i in range(30)]
t = 0
for _ in range(5):
    for w in ws:
        t += read_ext(w)
        write_ext(w, t % 7)
out.append(t)
w = Wide(1)
del w.a9
out.append(read_ext.__code__ is not None)
try:
    read_ext(w)
except AttributeError as e:
    out.append(str(e))
w.a9 = 3
out.append(read_ext(w))
w.__dict__["a8"] = 100
out.append(read_ext(w))

ss = [Shadow(i) for i in range(10)]
for _ in range(5):
    for s in ss:
        out.append(read_shadow(s))
        break
t = 0
for _ in range(20):
    for s in ss:
        t += read_shadow(s)[0]
out.append(t)
Desc.__set__ = lambda self, o, v: None
out.append(read_shadow(ss[0]))
del Desc.__set__
out.append(read_shadow(ss[0]))
Shadow.d = 7
out.append(read_shadow(ss[0]))


class DD:
    def __set__(self, o, v):
        o.__dict__["x"] = v * 2

    def __get__(self, o, t):
        return o.__dict__["x"] + 1


Shadow.x = DD()
out.append(read_shadow(ss[1]))
del Shadow.x
out.append(read_shadow(ss[1]))

t = 0
for i in range(200):
    o = Init(i, 2)
    t += o.total()
out.append(t)
t = 0
for i in range(200):
    o = Sub(i, 3)
    t += o.total() + o.d
out.append(t)
t = 0
for i in range(200):
    o = Odd(i)
    t += o.p * 2 + o.q
out.append(t)
out.append(list(vars(Odd(1))))
out.append(list(vars(Odd(2))))
o = Init(1, 2)
o.e = 5
o.a = 9
del o.b
o.f = 6
out.append(sorted(vars(o).items()))
o2 = Init(3, 4)
o2.__class__ = Sub
o2.d = 1
out.append(sorted(vars(o2).items()))
class K:
    LIMIT = 10
    NAME = "k"
    NOTHING = None
    RATIO = 1.5

    def __init__(self, v):
        self.v = v


def read_const(o):
    return o.LIMIT, o.NAME, o.NOTHING, o.RATIO, o.v


ks = [K(i) for i in range(20)]
t = []
for _ in range(10):
    for k in ks:
        r = read_const(k)
    t.append(r)
out.append(t[-1])
ks[3].LIMIT = 99
out.append(read_const(ks[3]))
out.append(read_const(ks[4]))
K.LIMIT = 11
out.append(read_const(ks[3]))
out.append(read_const(ks[4]))
del ks[3].LIMIT
out.append(read_const(ks[3]))
K.NAME = "renamed"
K.NOTHING = [1]
out.append(read_const(ks[5]))
del K.RATIO
try:
    read_const(ks[5])
except AttributeError as e:
    out.append(str(e))
K.RATIO = 2
out.append(read_const(ks[5]))
ks[5].__dict__["LIMIT"] = 7
out.append(read_const(ks[5]))
for line in out:
    print(line)
