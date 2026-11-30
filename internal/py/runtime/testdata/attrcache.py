# Attribute reads that native code answers from a per-site cache, against every change that must
# make the cache miss: the class gaining a data descriptor or __getattribute__, the attribute going,
# the instance changing class or __dict__, instances laying their attributes out differently.


class P:
    def __init__(self, x, y):
        self.x = x
        self.y = y


class Q:
    def __init__(self, x, y):
        self.y = y
        self.x = x


def total(ps):
    s = 0
    for p in ps:
        s += p.x
    return s


def read(p):
    return p.x


ps = [P(i, -i) for i in range(50)]
for i in range(200):
    t = total(ps)
print(t)
print(total([P(1, 2), Q(3, 4), P(5, 6), Q(7, 8)]))

p = P(10, 20)
for i in range(300):
    v = read(p)
print(v)
P.x = property(lambda self: "property")
print(read(p))
del P.x
print(read(p))


def getattribute(self, name):
    return "getattribute " + name


P.__getattribute__ = getattribute
print(read(p))
del P.__getattribute__
print(read(p))

del p.x
try:
    read(p)
except AttributeError as e:
    print("AttributeError", e)
p.x = 11
print(read(p))

q = Q(30, 40)
for i in range(300):
    v = read(q)
q.__class__ = P
print(read(q), type(q).__name__)
q.__dict__ = {"x": "replaced"}
print(read(q))


class S:
    __slots__ = ("x",)

    def __init__(self, x):
        self.x = x


s = S(5)
for i in range(300):
    v = read(s)
print(v)


class Counted:
    x = 0


c = Counted()
out = []
for i in range(5):
    out.append(read(c))
    Counted.x += 1
print(out)
c.x = "own"
print(read(c))


class Base:
    def __init__(self):
        self.x = "instance"


class Derived(Base):
    pass


d = Derived()
for i in range(300):
    v = read(d)
print(v)
Base.x = property(lambda self: "base property")
print(read(d))


# Stores: a value with no ref goes straight into the entry; anything that intercepts the store must
# still see it.
class Acc:
    def __init__(self):
        self.n = 0
        self.f = 0.0
        self.flag = None


def bump(a, k):
    for i in range(k):
        a.n = a.n + 1
        a.f = a.f + 0.5
        a.flag = i % 2 == 0
    return a.n, a.f, a.flag


a = Acc()
print(bump(a, 500), bump(Acc(), 3))


def store(o, v):
    o.n = v


for i in range(300):
    store(a, i)
print(a.n)
store(a, "text")
print(a.n)
store(a, 7)
print(a.n, a.__dict__)

seen = []


def setter(self, v):
    seen.append(v)


Acc.n = property(lambda self: "prop", setter)
store(a, 8)
print(a.n, seen, a.__dict__["n"])
del Acc.n


def setattr_hook(self, name, v):
    seen.append((name, v))
    object.__setattr__(self, name, v * 10)


Acc.__setattr__ = setattr_hook
store(a, 9)
print(a.n, seen[-1])
del Acc.__setattr__
store(a, 10)
print(a.n)



def storex(o, v):
    o.x = v


s2 = S(1)
for i in range(300):
    storex(s2, i)
print(s2.x)
try:
    store(s2, 1)
except AttributeError as e:
    print("AttributeError", e)


# Methods: a method site caches the class's function; the class changing, or an instance gaining an
# entry under the method's name, must make it miss.
class M:
    def __init__(self, v):
        self.v = v

    def get(self):
        return self.v

    @staticmethod
    def st():
        return "static"

    @classmethod
    def cm(cls):
        return cls.__name__


def call(m):
    return m.get()


def calls(ms):
    return [m.get() for m in ms]


m = M(1)
for i in range(300):
    r = call(m)
print(r, calls([M(2), M(3)]))
M.get = lambda self: "replaced"
print(call(m))
M.get = lambda self: self.v * 100
print(call(m))
m.get = lambda: "instance"
print(call(m), call(M(4)))
del m.get
print(call(m))
m.__dict__["get"] = lambda: "via dict"
print(call(m))
del m.__dict__["get"]
print(call(m))


class N(M):
    pass


n = N(5)
for i in range(300):
    r = call(n)
print(r)
N.get = lambda self: "override"
print(call(n), call(m))
del M.get
try:
    call(m)
except AttributeError as e:
    print("AttributeError", e)
print(call(n))


def static_and_class(o):
    return o.st(), o.cm()


for i in range(300):
    r = static_and_class(n)
print(r, static_and_class(m))
