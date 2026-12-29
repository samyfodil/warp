# A suspended async generator that no finalizer hook took is closed when it dies, as a generator
# is; one that awaits or yields instead is reported.
import gc, sys


class Aw:
    def __await__(self):
        yield


async def finishes():
    try:
        yield 1
    finally:
        print("  finally ran")


async def catches():
    try:
        yield 1
    except GeneratorExit:
        print("  got GeneratorExit")


async def awaits():
    try:
        yield 1
    finally:
        await Aw()


async def yields():
    try:
        yield 1
    finally:
        yield 2


async def plain():
    yield 1
    print("  not reached")


async def cyclic():
    try:
        me = yield 1
        yield 2
    finally:
        print("  cyclic finally ran")


async def coro_ignores():
    try:
        await Aw()
    finally:
        await Aw()


def step(a):
    try:
        a.send(None)
    except StopIteration:
        pass


sys.unraisablehook = lambda u: print("  unraisable", type(u.exc_value).__name__, u.exc_value)

for fn in (finishes, catches, awaits, yields, plain):
    print(fn.__name__)
    g = fn()
    step(g.asend(None))
    del g
    print("  dropped")

print("cycle")
g = cyclic()
step(g.asend(None))
step(g.asend(g))
del g
gc.collect()
print("  collected")

print("coroutine")
c = coro_ignores()
c.send(None)
try:
    c.close()
except RuntimeError as e:
    print("  ", e)
