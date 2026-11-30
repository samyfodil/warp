# Where an await may stand, as CPython's compiler decides it: a comprehension's body, which makes a
# generator expression an async one anywhere and a list, set or dict comprehension an async one
# that needs an async function (or a comprehension) around it; and the compiler's other
# SyntaxErrors, with CPython's messages.
cases = [
 "await x",
 "class C:\n    await x\n",
 "def f():\n    await x\n",
 "def f():\n    lambda: await x\n",
 "async def f():\n    lambda: await x\n",
 "def f():\n    return (await x for x in y)\n",
 "def f():\n    return (x async for x in y)\n",
 "def f():\n    return [await x for x in y]\n",
 "def f():\n    return {await x for x in y}\n",
 "def f():\n    return {k: await v for k, v in y}\n",
 "def f():\n    return [x async for x in y]\n",
 "def f():\n    return [(await x for x in y) for z in w]\n",
 "def f():\n    return [[await x for x in y] for z in w]\n",
 "def f():\n    return ([await x for x in y] for z in w)\n",
 "def f():\n    return [x for x in await y]\n",
 "def f():\n    return (x for x in await y)\n",
 "def f():\n    return (x for x in y if await z)\n",
 "async def f():\n    return [await x for x in y]\n",
 "async def f():\n    return [x async for x in y]\n",
 "def f():\n    async for x in y: pass\n",
 "def f():\n    async with y: pass\n",
 "async with y: pass\n",
 "[await x for x in y]\n",
 "(await x for x in y)\n",
 "def f():\n    def g():\n        return (await x for x in y)\n",
 "def f():\n    yield (await x for x in y)\n",
 "async def f():\n    return (x for x in await y)\n",
]
for c in cases:
    try:
        compile(c, 's', 'exec'); print(repr(c), 'ok')
    except SyntaxError as e:
        print(repr(c), 'SyntaxError', e.msg, e.lineno)

cases2 = [
 "def f():\n    [(yield) for x in y]", "def f():\n    {(yield) for x in y}", "def f():\n    {x: (yield) for x in y}",
 "def f():\n    ((yield) for x in y)", "def f():\n    [(yield from z) for x in y]", "def f():\n    [x for x in (yield)]",
 "import os\ndef f():\n    from os import *", "nonlocal x", "def f():\n    nonlocal x", "def f(a, a): pass", "return",
 "break", "continue", "async def f():\n    yield from x", "class C:\n    yield", "yield",
 "while 1:\n    def f():\n        break",
 "async def foo():\n    await abc\n    yield\n    return 123\n", "async def foo():\n    if 0:\n        yield\n    return 12\n",
 "async def foo():\n    yield\n    return\n", "def foo():\n    yield\n    return 1\n",
]
for c in cases2:
    try:
        compile(c, 's', 'exec'); print(repr(c), 'ok')
    except SyntaxError as e:
        print(repr(c), 'SyntaxError', e.msg, e.lineno)
import asyncio


async def wrap(n):
    return n


def make_arange(n):
    return (i * 2 for i in range(n) if await wrap(i))


async def run():
    return [i async for i in make_arange(5)], [v async for v in (await wrap(x) for x in range(3))]


print(asyncio.run(run()))

import warnings


async def agen():
    yield 1


def gen():
    yield 1


async def coro():
    pass


for name, make in [("athrow", lambda: agen().athrow(ValueError, ValueError(), None)),
                   ("athrow1", lambda: agen().athrow(ValueError())),
                   ("throw", lambda: gen().throw(ValueError, ValueError(), None)),
                   ("throw1", lambda: gen().throw(ValueError())),
                   ("coro", lambda: coro().throw(ValueError, ValueError())),
                   ("asend", lambda: agen().asend(None).throw(ValueError, ValueError()))]:
    with warnings.catch_warnings(record=True) as w:
        warnings.simplefilter("always")
        try:
            make()
        except ValueError:
            pass
    print(name, [(c.category.__name__, str(c.message)) for c in w])


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
