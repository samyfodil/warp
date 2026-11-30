import gc
import sys
import traceback
import types


def fib(n):
    if n < 2:
        return n
    return fib(n - 1) + fib(n - 2)


print(fib(12))


def add(a, b):
    return a + b


def loop(n):
    t = 0
    i = 0
    while i < n:
        t = add(t, i)
        i += 1
    return t


print(loop(1000))


def make(k):
    def inner(x):
        return x * k
    return inner


triple = make(3)


def use(n):
    t = 0
    for i in range(n):
        t += triple(i)
    return t


print(use(100))


def defaults(a, b=2):
    return a * 10 + b


def calls():
    return defaults(1) + defaults(1, 3)


print(calls())


def deep(n):
    if n == 0:
        return 1 // 0
    return deep(n - 1) + 1


try:
    deep(5)
except ZeroDivisionError:
    lines = traceback.format_exc().splitlines()
    print(len(lines), lines[-1])
    print([line.strip() for line in lines if line.strip().startswith("return")])


def risky(x):
    return 10 // x


def safe(x):
    try:
        return risky(x)
    except ZeroDivisionError:
        return -1


print([safe(i) for i in range(3)])


collect = gc.collect


def collects(n):
    if n == 0:
        collect()
        return n
    return collects(n - 1) + 1


print(collects(50))

K = 1


def readk():
    return K


other = types.FunctionType(readk.__code__, {"K": 2})


def both():
    return readk() + other()


print(both())

def depth(n):
    return depth(n + 1)


for limit in (150, 120):
    sys.setrecursionlimit(limit)
    try:
        depth(0)
    except RecursionError as e:
        print("recursion", e, len(traceback.extract_tb(e.__traceback__)))
sys.setrecursionlimit(1000)

getframe = sys._getframe


def frames(n):
    if n == 0:
        return getframe()
    return frames(n - 1)


f = frames(4)
names = []
while f is not None:
    names.append(f.f_code.co_name)
    f = f.f_back
print(names)
