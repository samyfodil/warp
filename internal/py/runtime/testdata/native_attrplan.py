
ga = getattr
ha = hasattr

class Safe(str):
    def __html__(self):
        return self

class Plain:
    pass

class Hook:
    def __getattr__(self, name):
        if name == "magic":
            return 1
        raise AttributeError(name)

class Strict:
    def __getattribute__(self, name):
        if name == "x":
            return 2
        raise AttributeError(name)

class Meta(type):
    def __getattr__(cls, name):
        if name == "meta":
            return 3
        raise AttributeError(name)

class WithMeta(metaclass=Meta):
    pass

class Prop:
    @property
    def p(self):
        raise AttributeError("p")

def probe(objs):
    out = []
    for o in objs:
        out.append(ha(o, "__html__"))
        out.append(ga(o, "_mask", "dflt"))
        out.append(ha(o, "magic"))
        out.append(ga(o, "meta", None))
        out.append(ha(o, "x"))
        out.append(ha(o, "p"))
        out.append(ha(o, "__getitem__"))
    return out

objs = ["s", 1, 2.5, None, True, (1,), [2], {3: 4}, {5}, b"b", 10**30, Safe("a"), Plain(), Hook(), Strict(), Prop(), list, dict, Plain, Safe, Hook, WithMeta]
for _ in range(4):
    print(probe(objs))

def hot(xs):
    n = 0
    for _ in range(200):
        for x in xs:
            if ha(x, "__html__"):
                n += 1
            if ga(x, "_mask", None) is None:
                n += 1000
    return n

print(hot(["s", 1, 2.5, None, True, (1,), [2], {3: 4}, 10**30, list, Safe("a"), Plain]))

p = Plain()
for i in range(3):
    print(ha(p, "late"), ga(p, "late", "none"))
Plain.late = lambda self: 1
for i in range(3):
    print(ha(p, "late"), ga(p, "late", "none") is not None)
del Plain.late
for i in range(3):
    print(ha(p, "late"), ga(p, "late", "none"))
p.__html__ = 5
print(ha(p, "__html__"))
Safe.__html__ = 7
for i in range(3):
    print(ha(Safe("b"), "__html__"), ga(Safe, "__html__", 0))
del Safe.__html__
for i in range(3):
    print(ha(Safe("b"), "__html__"), ha(Safe, "__html__"))
Plain.__html__ = lambda self: self
for i in range(3):
    print(ha(p, "__html__"), ha(Plain, "__html__"), ha(Plain(), "__html__"))
names = ["__html__", "late", "x"]
for i in range(3):
    print([ha(Plain, n) for n in names], [ga("s", n, i) for n in names])

class Gate:
    def __init__(self):
        self.on = False
    def __get__(self, o, t):
        if self.on:
            return 1
        raise AttributeError("x")

gate = Gate()

class Gated:
    x = gate

def gprobe(n):
    r = []
    for _ in range(n):
        r.append(ha(Gated, "x"))
        r.append(ga(Gated, "x", "dflt"))
    return r

for _ in range(300):
    a = gprobe(20)
print(a[:2])
gate.on = True
for _ in range(3):
    a = gprobe(20)
print(a[:2], a[-2:])

class GateExc(Exception):
    def __get__(self, o, t):
        if self.args[0][0]:
            return 1
        raise AttributeError("x")

st = [True]

class GatedExc:
    x = GateExc(st)

def eprobe(n):
    r = None
    for _ in range(n):
        r = ha(GatedExc, "x")
    return r

for _ in range(300):
    eprobe(20)
print(eprobe(1))
st[0] = False
print(eprobe(1))
