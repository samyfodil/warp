# Method loads of class attributes that are builtin methods (a compiled pattern's search, a match's
# group), in loops, next to class attributes that are builtin functions, which bind nothing, and a
# class whose attribute changes under the loop.
import re


def scan(p, items):
    t = 0
    for s in items:
        m = p.search(s)
        if m:
            t += int(m.group(1)) + m.end()
    return t


p = re.compile(r"(\d+)")
print(scan(p, ["a1", "b22", "c", "333"] * 50))
print(scan(re.compile(r"x(\d)"), ["x1", "yx2", "x"] * 20))


class C:
    ln = len

    def own(self, x):
        return -len(x)


def calls(c, n):
    t = 0
    for i in range(n):
        t += c.ln([1, 2]) + c.own("ab")
    return t


c = C()
print(calls(c, 100))
C.ln = abs
try:
    calls(c, 3)
except TypeError as e:
    print("TypeError", e)
C.ln = lambda self, x: 10
print(calls(c, 5))
