import sys


def gen():
    x = yield 1
    yield from [2, 3]


g = gen()
for a in ("__name__", "__qualname__", "gi_running", "gi_suspended", "gi_yieldfrom"):
    print(a, getattr(g, a))
print(g.gi_code.co_name, g.gi_frame.f_lineno, g.gi_frame.f_code is g.gi_code, g.gi_frame.f_back, g.gi_frame.f_locals)
next(g)
print(g.gi_suspended, g.gi_yieldfrom, g.gi_frame.f_lineno, g.gi_frame.f_locals)
g.send("sent")
print(g.gi_suspended, type(g.gi_yieldfrom).__name__, g.gi_frame.f_lineno, g.gi_frame.f_locals)
print(list(g), g.gi_frame, g.gi_suspended, g.gi_running, g.gi_yieldfrom, g.gi_code.co_firstlineno)
print(repr(g).split(" at ")[0], repr(gen()).startswith("<generator object gen at 0x"))


def outer():
    def inner():
        yield
    return inner()


print(outer().__qualname__, repr(outer()).split(" at ")[0])


async def co():
    pass


c = co()
print(c.__name__, c.__qualname__, c.cr_code.co_name, c.cr_running, c.cr_suspended, c.cr_await, c.cr_frame.f_code.co_name, c.cr_origin)
print(repr(c).split(" at ")[0])
c.close()
print(c.cr_frame, c.cr_suspended)


async def ag():
    yield 1


a = ag()
print(a.__name__, a.ag_code.co_name, a.ag_running, a.ag_await, a.ag_frame.f_code.co_name, a.ag_suspended, repr(a).split(" at ")[0])
sys.set_coroutine_origin_tracking_depth(2)


def mk():
    return co()


c2 = mk()
print([(f.replace("\\", "/").rsplit("/", 1)[-1], l, n) for f, l, n in c2.cr_origin])
c2.close()
sys.set_coroutine_origin_tracking_depth(0)
c3 = co()
print(c3.cr_origin)
c3.close()
g3 = gen()
g3.__name__ = "renamed"
g3.__qualname__ = "Q.renamed"
print(g3.__name__, g3.__qualname__, repr(g3).split(" at ")[0])
for name, v in (("__name__", 5), ("gi_running", 1), ("gi_frame", None), ("nope", 1)):
    try:
        setattr(g3, name, v)
    except (TypeError, AttributeError) as e:
        print(type(e).__name__, e)


def selfref():
    yield gs.gi_running, gs.gi_frame.f_lineno, gs.gi_frame.f_back is not None, gs.gi_frame.f_code.co_name


gs = selfref()
print(next(gs), gs.gi_running)
print(sorted(k for k in dir(g) if k.startswith("gi_")), sorted(k for k in dir(c) if k.startswith("cr_")))


def tb(f):
    try:
        f()
    except Exception as e:
        tbk = e.__traceback__
        out = []
        while tbk:
            out.append((tbk.tb_frame.f_code.co_name, tbk.tb_lineno))
            tbk = tbk.tb_next
        print(out)


tb(lambda: list(1 // x for x in [1, 0]))
tb(lambda: [1 // x for x in [1, 0]])
tb(lambda: {x: 1 // x for x in [1, 0]})
tb(lambda: (lambda: 1 // 0)())


def h():
    return sum(
        1 // x
        for x in [1, 0])


tb(h)


def multi():
    d = {}
    return (d[
        "missing"])


tb(multi)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
