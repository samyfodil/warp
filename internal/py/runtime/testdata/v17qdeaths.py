# Builtin calls whose argument is a temporary or the last reference to an object with a finalizer: the
# finalizer runs when the call returns (or when the register is overwritten), never before the call
# has read the argument, and what it does (appends to the log, rebinds a name, raises, collects) is seen
# in CPython's order.
import gc
import sys

log = []


class T:
    def __init__(self, n=0):
        self.n = n

    def __len__(self):
        return self.n

    def __del__(self):
        log.append("del%d" % self.n)


class Ctl:
    def __del__(self):
        log.append("ctl")
        globals()["rebound"] = "by finalizer"


rebound = "original"


def a1(n):
    log.append("start")
    r = len(T(n))
    log.append("after len %d" % r)
    return r


def a2(n):
    log.append("start")
    r = type(T(n)).__name__
    log.append("after type " + r)
    return r


def a3(n):
    log.append("start")
    r = str(T(n))[:2]
    log.append("after str")
    return r


def a4(n):
    log.append("start")
    r = isinstance(T(n), T)
    log.append("after isinstance %s" % r)
    return r


def a5(n):
    log.append("start")
    r = hasattr(T(n), "n"), getattr(T(n + 1), "n"), callable(T(n + 2))
    log.append("after attr")
    return r


def a6(n):
    log.append("start")
    r = isinstance(1, (str, T)), len([T(n), T(n + 1)])
    log.append("after list")
    return r


def a7(n):
    t = T(n)
    log.append("start")
    r = len(t)
    t = None
    log.append("after rebind %d" % r)
    return r


def a8(n):
    t = T(n)
    r = (len(t), str(t)[:2])
    del t
    log.append("deleted")
    return r


for f in (a1, a2, a3, a4, a5, a6, a7, a8):
    for i in range(300):
        f(i % 7)
    log.clear()
    res = f(3)
    print(f.__name__, res, log)
    log.clear()

# a finalizer that changes what the next builtin sees
def b1():
    return len(Ctl.__dict__), rebound


for _ in range(300):
    Ctl()
    b1()
print(rebound)
rebound = "original"
x = len([Ctl()])
print(x, rebound, log[-1:])
log.clear()


# a finalizer that raises: reported through the unraisable hook, the call's result stands
bad = []
sys.unraisablehook = lambda u: bad.append(str(u.exc_value))


class Raiser:
    def __len__(self):
        return 7

    def __del__(self):
        raise ValueError("from finalizer")


def c1():
    return len(Raiser())


for _ in range(300):
    c1()
print(c1(), len(bad), bad[:1])


# a finalizer that runs a full collection while the call's result is held only in a register
class Collector:
    def __len__(self):
        return 3

    def __del__(self):
        gc.collect()
        log.append("collected")


def d1():
    s = str(Collector())
    n = len(Collector())
    return [type(s).__name__, n, len(log)]


for _ in range(100):
    log.clear()
    d1()
log.clear()
print(d1(), log)

# the result of the call is the object itself or part of it
class Big:
    def __init__(self):
        self.items = [T(1), T(2)]

    def __len__(self):
        return len(self.items)

    def __del__(self):
        log.append("big")


def e1():
    return Big().items


def e2():
    return [len(Big()), len(Big().items)]


for _ in range(300):
    e1()
    e2()
log.clear()
r = e1()
print(len(r), log)
log.clear()
print(e2(), log)
log.clear()
r = None
print(log)

# recursion where each level's temporary dies when the level returns
def rec(n):
    if n == 0:
        return 0
    return len(T(n)) + rec(n - 1)


for _ in range(100):
    rec(5)
log.clear()
print(rec(4), log)
