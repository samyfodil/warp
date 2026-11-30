def squares_total(n):
    t = 0
    for i in range(n):
        t += i * i
    return t


print(squares_total(30))


def count(n):
    i = 0
    while i < n:
        yield i
        i += 1


print(list(count(5)), sum(count(101)), [x * 2 for x in count(3)], max(count(7)))
g = count(2)
print(next(g), next(g), next(g, "end"), list(g))


def echo():
    got = []
    while True:
        v = yield len(got)
        if v is None:
            break
        got.append(v)
    return got


e = echo()
print(next(e), e.send("a"), e.send("b"))
try:
    next(e)
except StopIteration as s:
    print("returned", s.value if False else "list", s.args)


def fib():
    a, b = 0, 1
    while True:
        yield a
        a, b = b, a + b


f = fib()
print([next(f) for _ in range(12)])


def inner():
    yield 1
    yield 2
    return "inner done"


def outer():
    r = yield from inner()
    yield r
    yield from [10, 20]
    yield from range(3)


print(list(outer()))


def tree(n):
    if n:
        yield from tree(n - 1)
        yield n
        yield from tree(n - 1)


print(list(tree(3)))
print(sum(x * x for x in range(10)), list(c for c in "abc" if c != "b"), any(x > 3 for x in [1, 5]), all(x for x in []))
data = {"a": 1, "b": 2}
print(sorted(k + str(v) for k, v in data.items()), tuple(i * j for i in range(3) for j in range(2)), dict((k, v) for k, v in [("x", 1)]))
base = 100
gen = (base + i for i in range(3))
base = 1000
print(list(gen))
lazy = (1 / x for x in [1, 0])
print(next(lazy))
try:
    next(lazy)
except ZeroDivisionError:
    print("lazily raised")


def guarded():
    try:
        yield "first"
        yield "second"
    finally:
        print("cleanup")


for v in guarded():
    print(v)
gd = guarded()
next(gd)
gd.close()
print("closed")


def catcher():
    while True:
        try:
            yield
        except ValueError as e:
            print("caught inside", e)
            yield "recovered"


c = catcher()
next(c)
print(c.throw(ValueError("bad")))
try:
    c.throw(KeyError("k"))
except KeyError as k:
    print("propagated", k)


def stubborn():
    try:
        yield 1
    except GeneratorExit:
        yield 2


s = stubborn()
next(s)
try:
    s.close()
except RuntimeError as err:
    print(err)


def bad_stop():
    yield 1
    raise StopIteration


try:
    list(bad_stop())
except RuntimeError as err:
    print(err)


def reentrant():
    yield next(me)


me = reentrant()
try:
    next(me)
except ValueError as err:
    print(err)
gen2 = count(1)
print(type(gen2).__name__, iter(gen2) is gen2, list(zip(count(3), "ab")), list(enumerate(count(2))))
try:
    count(3).send(1)
except TypeError as err:
    print(err)
