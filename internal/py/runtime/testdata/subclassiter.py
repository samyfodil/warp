for b in (enumerate, map, filter, zip, reversed):
    try:
        K = type("K", (b,), {})
        print(b.__name__, "ok")
    except TypeError as e:
        print(b.__name__, e)
class E(enumerate):
    def __next__(self):
        i, v = super().__next__()
        return i * 10, v
print(list(E("ab")), list(E("cd", 5)))
class Z(zip):
    pass
print(list(Z("ab", [1, 2])), type(iter(Z("a", "b"))).__name__)
class M(map):
    pass
m = M(str.upper, "xy")
print(next(m), list(m), iter(m) is m)
class R(reversed):
    def __length_hint__(self):
        return 99
r = R([1, 2, 3])
print(list(r), type(r).__name__)
class Fi(filter):
    pass
print(list(Fi(None, [0, 1, 2])), list(Fi(lambda x: x > 1, range(4))))
print(list(Z("ab", "cd", strict=True)))
try:
    list(Z("ab", "c", strict=True))
except ValueError as e:
    print(e)
print(list(E(iterable="xy", start=2)))
print(repr(E("a")).startswith("<__main__.E object at"), E("a") == E("a"))

class R(reversed): pass
r = R((1, 2))
print(type(r).__name__, list(r))
class Q:
    def __reversed__(self): return iter("zy")
print(type(R(Q())).__name__)

def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
