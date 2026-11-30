class P:
    def __init__(self, x, y):
        self.x = x
        self.y = y

p = P(1, 2)
d = p.__dict__
print(d, d is p.__dict__, vars(p) is d, type(d).__name__)
d["z"] = 3
print(p.z, list(d), len(d))
del p.x
print(d, hasattr(p, "x"))
p.x = 10
print(list(d.items()))

d[1] = "one"
print(d, p.y, p.x)
p.w = 4
print(d[1], d["w"], sorted(k for k in d if isinstance(k, str)))
del d[1]
print(d)

class AttrDict(dict):
    def __init__(self, *a, **k):
        super().__init__(*a, **k)
        self.__dict__ = self

a = AttrDict(u=1)
a.v = 2
print(a, a.u, a.v, a["v"], a.__dict__ is a)

q = P(5, 6)
old = q.__dict__
q.__dict__ = {"m": 7}
print(old, q.__dict__, q.m, hasattr(q, "x"))
old["x"] = 99
print(hasattr(q, "x"), q.__dict__)
q.n = 8
print(q.__dict__, old)
q.__dict__ = q.__dict__
print(q.__dict__)
try:
    q.__dict__ = [1]
except TypeError as e:
    print("TypeError", e)

class Big:
    pass

b = Big()
for i in range(50):
    setattr(b, "a%d" % i, i)
for i in range(0, 50, 3):
    delattr(b, "a%d" % i)
print(len(vars(b)), list(vars(b))[:5], b.a49, getattr(b, "a3", None))
b.a3 = "back"
print(list(vars(b))[-1], b.a3)

c = Big()
c.__dict__["\x00PyClass"] = "user"
print(type(c).__name__, c.__dict__)

class A:
    pass

class B:
    pass

class S:
    __slots__ = ("k",)

x = A()
x.f = 1
x.__class__ = B
print(type(x).__name__, x.f, isinstance(x, B))
try:
    x.__class__ = S
except TypeError as e:
    print("TypeError", e)
try:
    x.__class__ = 5
except TypeError as e:
    print("TypeError", e)
try:
    x.__class__ = int
except TypeError as e:
    print("TypeError", e)

import copy
p2 = copy.copy(p)
print(p2.__dict__ == p.__dict__, p2.__dict__ is p.__dict__)
p3 = copy.deepcopy(p)
print(p3.__dict__)

class Counted:
    def __init__(self):
        self.n = 0

objs = [Counted() for _ in range(200)]
for i, o in enumerate(objs):
    o.n = i
    o.__dict__["sq"] = i * i
print(sum(o.n for o in objs), sum(o.sq for o in objs))

def tri(n):
    s = 0
    for i in range(n):
        s += i
    return s

print(tri(1000))
