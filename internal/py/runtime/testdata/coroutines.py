def poly(n):
    s = 0
    for i in range(n):
        s += i * i - 3 * i + 2
    return s


print(poly(40))


class Sleep:
    def __init__(self, ticks):
        self.ticks = ticks

    def __await__(self):
        for i in range(self.ticks):
            got = yield ("sleep", i)
            if got is not None:
                print("woken with", got)
        return self.ticks * 10


async def leaf(x):
    return x * 2


async def middle(x):
    a = await leaf(x)
    b = await Sleep(2)
    return a + b


def run(coro):
    trace = []
    try:
        val = coro.send(None)
        while True:
            trace.append(val)
            val = coro.send(len(trace))
    except StopIteration as stop:
        return stop.value, trace


print(run(middle(5)))
c = leaf(3)
print(type(c).__name__, c.__class__.__name__)
try:
    c.send(None)
except StopIteration as e:
    print("returned", e.value)
try:
    c.send(None)
except RuntimeError as e:
    print("RuntimeError:", e)


class Ticker:
    def __init__(self, n):
        self.i, self.n = 0, n

    def __aiter__(self):
        return self

    async def __anext__(self):
        if self.i >= self.n:
            raise StopAsyncIteration
        self.i += 1
        await Sleep(1)
        return self.i


class Res:
    def __init__(self, name, swallow=False):
        self.name, self.swallow = name, swallow

    async def __aenter__(self):
        print("enter", self.name)
        await Sleep(1)
        return self.name.upper()

    async def __aexit__(self, typ, val, tb):
        print("exit", self.name, typ.__name__ if typ else None, val)
        return self.swallow


async def main():
    total = 0
    async for v in Ticker(3):
        total += v
    else:
        print("ticker done", total)
    async for v in Ticker(5):
        if v == 2:
            continue
        if v == 4:
            break
        print("tick", v)
    async with Res("a") as name, Res("b") as other:
        print("inside", name, other)
    async with Res("c", swallow=True):
        raise ValueError("boom")
    try:
        async with Res("d"):
            raise KeyError("k")
    except KeyError as e:
        print("propagated", repr(e))
    for i in range(3):
        async with Res("loop%d" % i):
            if i == 1:
                break
    vals = [await leaf(i) for i in range(4)]
    print("comprehension", vals)
    try:
        await Sleep(1) + 1
    except TypeError as e:
        print("TypeError:", e)
    return total


print(run(main()))


async def raiser():
    await Sleep(1)
    raise IndexError("deep")


async def catcher():
    try:
        await raiser()
    except IndexError as e:
        return "caught " + str(e)


print(run(catcher()))
co = middle(1)
print(co.send(None))
try:
    co.throw(ValueError("injected"))
except ValueError as e:
    print("thrown out:", e)
co2 = middle(1)
co2.send(None)
co2.close()
print("closed")


async def bad_await():
    await 5


try:
    run(bad_await())
except TypeError as e:
    print("TypeError:", e)


async def no_aiter():
    async for x in 3:
        pass


try:
    run(no_aiter())
except TypeError as e:
    print("TypeError:", e)


async def no_amgr():
    async with 3:
        pass


try:
    run(no_amgr())
except TypeError as e:
    print("TypeError:", e)


class Scheduler:
    def __init__(self):
        self.ready = []

    def spawn(self, coro, name):
        self.ready.append((coro, name))

    def run(self):
        while self.ready:
            coro, name = self.ready.pop(0)
            try:
                coro.send(None)
                self.ready.append((coro, name))
            except StopIteration as stop:
                print(name, "finished with", stop.value)


async def worker(name, n):
    for i in range(n):
        await Sleep(1)
        print(name, "step", i)
    return name * n


sched = Scheduler()
sched.spawn(worker("x", 2), "X")
sched.spawn(worker("y", 3), "Y")
sched.run()
w = middle(2).__await__()
print(next(w))

# The generator a coroutine's __await__ returns runs the coroutine: its errors name a coroutine,
# and a closed or finished one cannot be awaited again.
import types


@types.coroutine
def pause():
    yield 1


async def resumable():
    await pause()
    return "r"


aw = resumable().__await__()
print(aw.send(None))
aw.close()
try:
    aw.send(None)
except RuntimeError as e:
    print("RuntimeError", e)
aw = resumable().__await__()
try:
    aw.send(5)
except TypeError as e:
    print("TypeError", e)
aw.close()


async def stops():
    raise StopIteration


try:
    stops().__await__().send(None)
except RuntimeError as e:
    print("RuntimeError", e)
aw = resumable().__await__()
aw.send(None)
try:
    aw.send(None)
except StopIteration as e:
    print("StopIteration", e.value)
try:
    aw.send(None)
except RuntimeError as e:
    print("RuntimeError", e)
