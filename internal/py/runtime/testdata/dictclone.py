log = []

class K:
    def __init__(self, n, h):
        self.n = n
        self.h = h
    def __hash__(self):
        return self.h
    def __eq__(self, o):
        log.append((self.n, getattr(o, "n", o)))
        return isinstance(o, K) and self.n == o.n
    def __repr__(self):
        return "K%d" % self.n

def pairs(n):
    return [K(i, i // 2) for i in range(n)]

def run(name, src):
    for op, fn in (("dict", lambda s: dict(s)), ("copy", lambda s: s.copy()), ("unpack", lambda s: {**s}),
                   ("update", lambda s: ({}).update(s)), ("or_r", lambda s: s | {}), ("or_l", lambda s: {} | s)):
        del log[:]
        fn(src)
        print(name, op, len(log))

def build(n):
    d = {}
    for k in pairs(n):
        d[k] = 1
    return d

for n in (2, 4, 5, 6, 8, 10, 11, 12, 20, 22):
    run("clean%d" % n, build(n))

d = build(6)
d.popitem()
run("pop6", d)
d = build(4)
del d[next(iter(d))]
run("hole4", d)
d = build(10)
for k in list(d)[:2]:
    del d[k]
run("holes10_2", d)
d = build(10)
for k in list(d)[:6]:
    del d[k]
run("holes10_6", d)
d = build(10)
d.clear()
for k in pairs(4):
    d[k] = 1
run("clear_refill", d)
del log[:]
fk = dict.fromkeys(pairs(6))
print("fromkeys build", len(log))
run("fromkeys", fk)
del log[:]
fk = dict.fromkeys(build(6))
print("fromkeys dict build", len(log))
run("fromkeysd", fk)
del log[:]
comp = {k: 1 for k in pairs(8)}
print("comp build", len(log))
run("comp", comp)
p = pairs(6)
del log[:]
lit6 = {p[0]: 0, p[1]: 1, p[2]: 2, p[3]: 3, p[4]: 4, p[5]: 5}
print("lit6 build", len(log))
run("lit6", lit6)
q = pairs(16)
del log[:]
lit16 = {q[0]: 0, q[1]: 1, q[2]: 2, q[3]: 3, q[4]: 4, q[5]: 5, q[6]: 6, q[7]: 7, q[8]: 8, q[9]: 9,
         q[10]: 10, q[11]: 11, q[12]: 12, q[13]: 13, q[14]: 14, q[15]: 15}
print("lit16 build", len(log))
run("lit16", lit16)
d = {p[0]: 0, p[1]: 1, p[2]: 2, p[3]: 3, p[4]: 4, p[5]: 5}
for _ in range(2):
    d.popitem()
run("lit6pop2", d)

# a merge into a non-empty target, where the target's keys meet the source's
del log[:]
t = {K(100, 0): 1}
t.update(build(4))
print("update nonempty", len(log))

# mutation during update
class M:
    def __init__(self, target, h):
        self.t = target
        self.h = h
    def __hash__(self):
        return self.h
    def __eq__(self, o):
        self.t[len(self.t) + 1000] = 1
        return False

src = {}
src[M(src, 1)] = 1
src[M(src, 1)] = 2
try:
    {}.update(src)
    t = {}
    t.update({0: 0})
    t.update(src)
    print("no error")
except RuntimeError as e:
    print("RuntimeError", e)

# compiler_dict: up to 15 pairs are hashed after all are evaluated, a longer run as each pair is
order = []

class H:
    def __init__(self, n):
        self.n = n
    def __hash__(self):
        order.append("h%d" % self.n)
        return self.n

def k(n):
    order.append("k%d" % n)
    return H(n)

def v(n):
    order.append("v%d" % n)
    return n

def display(n, star=-1):
    parts = ["k(%d): v(%d)" % (i, i) if i != star else "**{}" for i in range(n)]
    return "{" + ", ".join(parts) + "}"

for n, star in ((3, -1), (15, -1), (16, -1), (18, -1), (35, -1), (6, 2), (20, 3), (20, 18)):
    del order[:]
    exec(display(n, star), {"k": k, "v": v})
    print("order", n, star, " ".join(order))
