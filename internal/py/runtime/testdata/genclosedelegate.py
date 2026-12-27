# Closing a generator suspended in yield from, or throwing GeneratorExit into it, closes the
# delegate (gen_close_iter) and raises GeneratorExit at the yield from, as CPython's _gen_throw does;
# an async generator's aclose() and athrow() throw into what it awaits instead.
import gc


def churn(n):
    return [(i, i + 1, i + 2, i + 3, i + 4, i + 5) for i in range(n)]


def sub():
    try:
        yield 1
    except GeneratorExit:
        print("sub exit")
        return 5


def outer():
    x = yield from sub()
    print("after", x)
    yield 2


g = outer()
next(g)
g.close()
print("closed", g.gi_frame)

g = outer()
next(g)
try:
    g.throw(GeneratorExit)
except GeneratorExit:
    print("GeneratorExit out")


class Sub:
    def __init__(self, fail):
        self.fail = fail

    def __iter__(self):
        return self

    def __next__(self):
        return 1

    def throw(self, *a):
        print("throw", a[0])
        raise a[0]

    def close(self):
        print("close")
        churn(200)
        gc.collect()
        if self.fail:
            raise ValueError("close failed")


class Exit(GeneratorExit):
    pass


def gen(fail):
    try:
        yield from Sub(fail)
    except ValueError as e:
        print("gen caught", e)
    except GeneratorExit:
        print("gen exit")
        raise


gc.set_threshold(1)
for i in range(5):
    g = gen(False)
    next(g)
    g.close()
    g = gen(True)
    next(g)
    g.close()
    g = gen(False)
    next(g)
    try:
        g.throw(Exit)
    except GeneratorExit as e:
        print("thrown", type(e).__name__)
    g = gen(False)
    next(g)
    try:
        g.throw(KeyError("k"))
    except KeyError as e:
        print("KeyError", e)
gc.set_threshold(700)


class NoClose:
    def __iter__(self):
        return self

    def __next__(self):
        return 1


def plain():
    try:
        yield from NoClose()
    finally:
        print("plain finally")


g = plain()
next(g)
g.close()


class Awaitable:
    def __await__(self):
        try:
            yield "waiting"
        except GeneratorExit:
            print("await got GeneratorExit")
            raise


async def coro():
    try:
        await Awaitable()
    finally:
        print("coro finally")


c = coro()
print(c.send(None))
c.close()


async def agen():
    try:
        yield 1
    finally:
        await Awaitable()
        print("agen finally done")


a = agen()
aw = a.__anext__()
try:
    aw.send(None)
except StopIteration as e:
    print("anext", e.value)
ac = a.aclose()
print("aclose step", ac.send(None))
try:
    ac.send(None)
except StopIteration:
    print("aclose done")


async def agen2():
    try:
        yield 1
    except GeneratorExit:
        print("agen2 exit")
        raise


async def inner():
    try:
        await Awaitable()
    except GeneratorExit:
        print("inner exit")
        raise


async def agen3():
    yield 1
    await inner()


a = agen3()
try:
    a.__anext__().send(None)
except StopIteration as e:
    print("anext", e.value)
an = a.__anext__()
print("step", an.send(None))
try:
    an.throw(GeneratorExit)
except GeneratorExit:
    print("anext throw GeneratorExit out")
