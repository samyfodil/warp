import sys, types, gc
import collections.abc as cabc


def mix(n):
    t = 0
    for i in range(n):
        t += i * 13 % 7
    return t


print(mix(80))


class Tick:
    def __await__(self):
        v = yield "tick"
        return v


def run(coro, sends=()):
    sends = list(sends)
    log = []
    try:
        v = coro.send(None)
        while True:
            log.append(v)
            v = coro.send(sends.pop(0) if sends else None)
    except StopIteration as e:
        return e.value, log


async def agen(n):
    for i in range(n):
        got = await Tick()
        yield i * 10
    yield "last"


async def consume():
    out = []
    async for x in agen(3):
        out.append(x)
    return out


print(run(consume()))
g = agen(2)
print(type(g).__name__, isinstance(g, types.AsyncGeneratorType), isinstance(g, cabc.AsyncGenerator), isinstance(g, cabc.AsyncIterator))
print(type(g.__anext__()).__name__, type(g.athrow(ValueError)).__name__, type(g.aclose()).__name__, g.__aiter__() is g)


async def echo():
    received = []
    try:
        while True:
            v = yield len(received)
            received.append(v)
    finally:
        print("echo finally", received)


async def drive_echo():
    e = echo()
    print(await e.__anext__())
    print(await e.asend("a"))
    print(await e.asend("b"))
    await e.aclose()
    try:
        await e.__anext__()
    except StopAsyncIteration:
        print("closed stops")


run(drive_echo())


async def catcher():
    try:
        yield 1
    except KeyError as k:
        yield f"caught {k!r}"
    yield 3


async def drive_throw():
    c = catcher()
    print(await c.__anext__())
    print(await c.athrow(KeyError("x")))
    print(await c.__anext__())
    try:
        await c.athrow(ValueError, ValueError("v"))
    except ValueError as e:
        print("propagated", e)


run(drive_throw())


async def stubborn():
    try:
        yield 1
    except GeneratorExit:
        yield 2


async def drive_stubborn():
    s = stubborn()
    await s.__anext__()
    try:
        await s.aclose()
    except RuntimeError as e:
        print(e)


run(drive_stubborn())


async def bad():
    raise StopAsyncIteration
    yield


async def drive_bad():
    try:
        await bad().__anext__()
    except RuntimeError as e:
        print(e)


run(drive_bad())


async def comps():
    a = [x async for x in agen(3)]
    b = {x async for x in agen(2) if x != "last"}
    c = {str(x): x async for x in agen(1)}
    d = [await Tick() for _ in range(2)]
    e = [y async for x in agen(1) for y in (x, x)]
    gx = (x * 2 async for x in agen(2) if x != "last")
    f = [v async for v in gx]
    h = (await Tick() for _ in range(2))
    k = [v async for v in h]
    return a, sorted(b), c, d, e, f, k, type(gx).__name__


print(run(comps(), sends=["s1", "s2", "s3"]))


async def nexts():
    it = aiter(agen(1))
    print(await anext(it))
    print(await anext(it))
    print(await anext(it, "dflt"))
    try:
        await anext(it)
    except StopAsyncIteration:
        print("anext exhausted")
    try:
        anext(1)
    except TypeError as e:
        print(e)
    try:
        aiter(1)
    except TypeError as e:
        print(e)


run(nexts())


async def reuse():
    g = agen(1)
    aw = g.__anext__()
    await aw
    try:
        await aw
    except RuntimeError as e:
        print(e)


run(reuse())


async def slow():
    await Tick()
    yield 1


async def overlap():
    s = slow()
    a = s.__anext__()
    a.send(None)
    try:
        s.__anext__().send(None)
    except RuntimeError as e:
        print(e)


run(overlap())

seen = []
def firstiter(g):
    seen.append(("first", type(g).__name__))
def finalizer(g):
    seen.append(("final", type(g).__name__))
    g.aclose().send(None) if False else None


old = sys.get_asyncgen_hooks()
print(old)
sys.set_asyncgen_hooks(firstiter=firstiter, finalizer=finalizer)
print(sys.get_asyncgen_hooks()[0] is firstiter)


async def partial():
    g = agen(5)
    print(await g.__anext__())


run(partial())
gc.collect()
print(seen)
sys.set_asyncgen_hooks(*old)
try:
    sys.set_asyncgen_hooks(firstiter=1)
except TypeError as e:
    print(e)
