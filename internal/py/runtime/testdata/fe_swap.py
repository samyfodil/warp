log = []


class P:
    def __init__(self, name):
        object.__setattr__(self, "name", name)

    def __setattr__(self, k, v):
        log.append(("set", self.name, k, v))
        object.__setattr__(self, k, v)

    def __getattribute__(self, k):
        v = object.__getattribute__(self, k)
        if k != "name":
            log.append(("get", object.__getattribute__(self, "name"), k))
        return v


def swap2(a, b):
    a, b = b, a
    return a, b


def swap3(a, b, c):
    a, b, c = c, b, a
    return a, b, c


def rot(a, b, c):
    a, b, c = b, c, a
    return a, b, c


def mixed(a, b):
    a, b = a + b, a - b
    return a, b


def deps(x):
    y = 1
    x, y = y, x
    x, y = x + y, x * y
    return x, y


def order(p, q):
    p.v, q.v = q.v, p.v
    return log[:]


def listform(a, b):
    [a, b] = b, a
    return a, b


def nested(a, b, c):
    (a, b), c = (b, a), a
    return a, b, c


def sub(xs):
    xs[0], xs[1] = xs[1], xs[0]
    i = 0
    i, xs[i] = 1, 99
    return xs, i


def many(a, b, c, d, e):
    a, b, c, d, e = e, d, c, b, a
    return a, b, c, d, e


def wrong_len(a, b):
    try:
        a, b = 1, 2, 3
    except ValueError as e:
        print("ValueError", e)
    try:
        a, b, c = 1, 2
    except ValueError as e:
        print("ValueError", e)
    try:
        a, b = a, b, 3
    except ValueError as e:
        print("ValueError", e)


def cell(a, b):
    def f():
        return a, b
    a, b = b, a
    return f()


def unbound():
    try:
        a, b = b, 1
    except UnboundLocalError as e:
        print("Unbound", e)


def starred(a, b, c):
    a, *b = c, a, b
    x, y, z = *b, 1
    return a, b, x, y, z


class C:
    x, y = 1, 2
    x, y = y, x


g1, g2 = 1, 2
g1, g2 = g2, g1
print(swap2(1, 2), swap3(1, 2, 3), rot(1, 2, 3), mixed(5, 3), deps(4), listform(1, 2), nested(1, 2, 3))
print(sub([1, 2, 3]), many(1, 2, 3, 4, 5), cell(1, 2), g1, g2, C.x, C.y)
print(order(P("p"), P("q")) if False else "skip")
p, q = P("p"), P("q")
object.__setattr__(p, "v", 1)
object.__setattr__(q, "v", 2)
print(order(p, q))
wrong_len(1, 2)
unbound()
print(starred(1, 2, 3))
