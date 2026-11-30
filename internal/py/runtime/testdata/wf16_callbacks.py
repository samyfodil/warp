import sys, functools, itertools, operator

def chain(n, f):
    return f() if n == 0 else chain(n - 1, f) + 1

def key_deep(x):
    return chain(10, lambda: -x)

print(sorted(range(8), key=key_deep))
print(list(map(lambda v: chain(5, lambda: v), range(5))))
print(functools.reduce(lambda a, b: chain(3, lambda: a + b), range(10)))
print(list(filter(lambda v: chain(2, lambda: v % 2) == 3, range(10))))

class Bad(Exception): pass
def raiser():
    raise Bad("deep")

def through_sorted():
    try:
        sorted(range(5), key=lambda v: chain(8, raiser))
    except Bad as e:
        tb = e.__traceback__
        names = []
        while tb:
            names.append(tb.tb_frame.f_code.co_name)
            tb = tb.tb_next
        return names
print(through_sorted())

def through_map():
    try:
        list(map(lambda v: chain(3, raiser), range(3)))
    except Bad:
        return "map bad"
print(through_map())

def callback_chain(n):
    if n == 0:
        return sorted([3, 1, 2], key=lambda v: chain(4, lambda: v))
    return callback_chain(n - 1)
print(callback_chain(50))

def nested_callbacks(n):
    if n == 0:
        return 0
    return sum(map(lambda _: nested_callbacks(n - 1) + 1, range(2)))
print(nested_callbacks(8))

class Cmp:
    def __init__(self, v): self.v = v
    def __lt__(self, o): return chain(3, lambda: self.v - o.v) - 3 < 0
    def __eq__(self, o): return self.v == o.v
    def __hash__(self): return chain(2, lambda: hash(self.v))
print([c.v for c in sorted(Cmp(v) for v in (5, 2, 8, 1))])
print(len({Cmp(i % 3) for i in range(10)}))

def repr_chain():
    class R:
        def __repr__(self): return "R" + str(chain(3, lambda: 1))
        def __str__(self): return "S" + repr(self)
        def __len__(self): return chain(2, lambda: 4)
        def __bool__(self): return chain(2, lambda: 0) == 2
        def __getitem__(self, i): return chain(2, lambda: i)
        def __iter__(self): return iter([chain(1, lambda: 7)])
        def __contains__(self, v): return chain(2, lambda: 0) == 2
        def __enter__(self): return chain(2, lambda: 5)
        def __exit__(self, *a): chain(2, lambda: 0)
        def __add__(self, o): return chain(2, lambda: 11)
        def __getattr__(self, n): return chain(2, lambda: len(n))
    r = R()
    with r as e:
        pass
    return [repr(r), str(r), len(r), bool(r), r[3], list(r), 5 in r, e, r + 1, r.zzz]
print(repr_chain())

def partial_chain():
    p = functools.partial(chain, 3)
    return [p(lambda: i) for i in range(3)]
print(partial_chain())

def exc_in_callback_caught_by_native_caller():
    def level(n):
        if n == 0:
            return sorted([2, 1], key=lambda v: chain(4, raiser))
        try:
            return level(n - 1)
        except Bad:
            if n == 3:
                return "caught at 3"
            raise
    return level(6)
print(exc_in_callback_caught_by_native_caller())

def gen_in_chain():
    def g(n):
        for i in range(n):
            yield chain(3, lambda: i)
    return sum(g(10)), list(itertools.islice(g(100), 3))
print(gen_in_chain())

import asyncio
async def leaf(i):
    await asyncio.sleep(0)
    return chain(4, lambda: i)
async def mid(i):
    a = await leaf(i)
    b = await asyncio.gather(leaf(i), leaf(i + 1))
    return a + sum(b)
async def failing():
    await asyncio.sleep(0)
    return chain(3, raiser)
async def main():
    r = await asyncio.gather(*(mid(i) for i in range(5)))
    try:
        await failing()
    except Bad as e:
        r.append("failed " + str(e))
    return r
print(asyncio.run(main()))
