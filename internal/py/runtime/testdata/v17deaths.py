# Reference-count deaths in the middle of hot code: finalizers that run on a temporary, on an
# overwritten local or attribute, on an argument of a call, that resurrect, that raise, that
# touch the object graph the running function is reading, and weakrefs that clear on the way.
import gc
import sys
import weakref

log = []


class T:
    def __init__(self, n):
        self.n = n

    def __del__(self):
        log.append(self.n)


def temp_in_expr(i):
    return T(i).n + 1


def overwritten(i):
    x = T(i)
    x = T(-i)
    return x.n


def attr_overwrite(o, i):
    o.t = T(i)
    o.t = None
    return len(log)


def call_arg(i):
    return max(T(i).n, 0)


def del_stmt(i):
    x = T(i)
    del x
    return log[-1]


def chain(i):
    return T(i).n, T(i + 1000).n


class Holder:
    pass


h = Holder()
for i in range(300):
    temp_in_expr(i)
    overwritten(i)
    attr_overwrite(h, i)
    call_arg(i)
    del_stmt(i)
    chain(i)
print(len(log), log[:12], log[-6:])
log.clear()
print(overwritten(5), log)
log.clear()
print(chain(1), log)

# a finalizer that reads and writes what the running function holds
class Spy:
    shared = None

    def __del__(self):
        if Spy.shared is not None:
            Spy.shared.append(len(Spy.shared))
            Spy.shared.pop(0)


def uses_list(i):
    lst = [1, 2, 3]
    Spy.shared = lst
    s = Spy()
    s = None
    return lst, sum(lst)


for i in range(300):
    r = uses_list(i)
print(r)

# resurrection: the finalizer stores self, and the object dies again later
keep = []


class Phoenix:
    deaths = 0

    def __del__(self):
        Phoenix.deaths += 1
        if Phoenix.deaths < 3:
            keep.append(self)


def burn():
    Phoenix()
    return Phoenix.deaths


for _ in range(5):
    burn()
    keep.clear()
    gc.collect()
print(Phoenix.deaths)

# a raising finalizer: the error goes to sys.unraisablehook, the running function carries on
unraised = []
sys.unraisablehook = lambda u: unraised.append((type(u.exc_value).__name__, str(u.exc_value)))


class Bad:
    def __del__(self):
        raise RuntimeError("from del")


def run_bad(i):
    Bad()
    return i


for i in range(200):
    run_bad(i)
print(len(unraised), unraised[:1])

# weakrefs cleared on the death, callbacks run at the death
events = []


class W:
    pass


def weak_roundtrip(i):
    w = W()
    r = weakref.ref(w, lambda ref: events.append(i))
    x = r() is w
    del w
    return x, r()


for i in range(300):
    out = weak_roundtrip(i)
print(out, len(events), events[-2:])

# a death whose cascade frees a long chain, and objects that die together
class Link:
    def __init__(self, nxt, n):
        self.nxt = nxt
        self.n = n

    def __del__(self):
        order.append(self.n)


order = []


def build_and_drop(n):
    head = None
    for i in range(n):
        head = Link(head, i)
    head = None
    return len(order)


print(build_and_drop(5), order)
order.clear()
for _ in range(200):
    build_and_drop(3)
print(len(order), order[:6])

# containers dying with items inside, a dict value replaced, a list slot overwritten
order.clear()


def container_deaths():
    d = {"a": Link(None, 1)}
    d["a"] = Link(None, 2)
    l = [Link(None, 3), Link(None, 4)]
    l[0] = None
    del l[:]
    d.clear()
    return list(order)


print(container_deaths())
for _ in range(300):
    order.clear()
    container_deaths()
print(order)

# an exception holding a frame that holds an object: the finalizer runs when the exception is dropped
order.clear()


def raises_with_local():
    l = Link(None, 99)
    raise ValueError("held")


for i in range(100):
    try:
        raises_with_local()
    except ValueError:
        pass
print(len(order), order[:3])

# a generator suspended with a local, closed, and one collected
order.clear()


def gen():
    l = Link(None, 7)
    yield 1
    yield 2


g = gen()
next(g)
g.close()
for _ in range(100):
    g = gen()
    next(g)
    g = None
print(len(order))

# gc.collect from inside a finalizer, with the cyclic garbage the running function made
order.clear()


class Cycle:
    def __init__(self, n):
        self.n = n
        self.me = self

    def __del__(self):
        order.append(self.n)
        gc.collect()


def cycles(n):
    for i in range(n):
        Cycle(i)
    gc.collect()
    return len(order)


print(cycles(50), sorted(order)[:5])
print(sys.getrefcount(h) > 0)
