import types

def f(a, b=1):
    return a + b

c = f.__code__
c2 = c.replace(co_name="g", co_flags=c.co_flags | 0x100)
print(c2.co_name, c2.co_flags & 0x100, c.co_name, c2 is c, type(c2).__name__)
for kw in ({"co_name": 1}, {"co_flags": "x"}, {"co_varnames": []}, {"nope": 1}):
    try:
        c.replace(**kw)
    except TypeError as e:
        print(e)
try:
    c.replace(1)
except TypeError as e:
    print(e)

@types.coroutine
def sleep0():
    got = yield "tick"
    return got

async def main():
    r = await sleep0()
    return r

co = main()
print(co.send(None))
try:
    co.send("value")
except StopIteration as e:
    print("result", e.value)

def gen():
    yield 1
g = gen()
print(g.gi_code is gen.__code__)
gen.__code__ = gen.__code__.replace(co_flags=gen.__code__.co_flags | 0x100)
g2 = gen()
print(g.gi_code is g2.gi_code, g2.gi_code.co_flags & 0x100)

async def await_plain():
    await g

try:
    await_plain().send(None)
except TypeError as e:
    print(e)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
