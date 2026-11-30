# Calls whose result dies at once (a call as a statement), with results whose last reference is the
# dying destination, results that alias the callee or an argument, weakref callbacks, builtins and
# exceptions: destructors and callbacks run where CPython runs them.
import weakref

log = []


class D:
    def __init__(self, n):
        self.n = n

    def __del__(self):
        log.append(("del", self.n))


def mk(n):
    return D(n)


def ident(x):
    return x


def keep(x, box):
    box.append(x)
    return x


def selfref():
    def h():
        return h
    return h


def boom(n):
    if n % 7 == 3:
        raise ValueError(n)
    return D(-n)


def gen(n):
    try:
        yield n
    finally:
        log.append(("fin", n))


def cb(r):
    log.append(("cb",))


def run(n):
    box = []
    i = 0
    while i < n:
        mk(i)
        log.append(("after mk", i))
        ident(D(100 + i))
        log.append(("after ident", i))
        keep(D(200 + i), box)
        h = selfref()
        h()
        h()()
        str("abc")
        type(D(300 + i))
        len([D(400 + i)])
        isinstance(D(500 + i), D)
        try:
            boom(i)
        except ValueError as e:
            log.append(("caught", e.args[0]))
        g = gen(i)
        next(g)
        gen(i)
        del g
        log.append(("after gen", i))
        o = D(600 + i)
        w = weakref.ref(o, cb)
        ident(o)
        del o
        log.append(("after weak", i, w() is None))
        i += 1
    return len(box)


total = run(300)
print(total, len(log))
for e in log[:60]:
    print(e)
print(log[-20:])
