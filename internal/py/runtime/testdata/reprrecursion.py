# repr, str and comparisons count against the C recursion limit as _Py_EnterRecursiveCall does, so a
# __repr__, __str__ or __eq__ that recurses raises RecursionError instead of overflowing the host stack.
class R:
    def __repr__(self):
        return repr(self)
class S:
    def __str__(self):
        return str(self)
class E:
    def __eq__(self, o):
        return self == o
for f in (lambda: repr(R()), lambda: str(S()), lambda: E() == E(), lambda: [R()].__repr__()):
    try:
        f()
    except RecursionError as e:
        print("RecursionError", e)


class Foo:
    pass


# object.__str__ as __repr__ recurses natively, with no Python frame (test_descr's test_repr_as_str).
# Which of CPython's guards trips first (repr's or a wrapper call's) names the message differently.
Foo.__repr__ = Foo.__str__
for f in (str, repr):
    try:
        f(Foo())
    except RecursionError:
        print("RecursionError")
l = []
l.append(l)
print(repr(l))
d = {}
d[1] = d
print(d)
x = []
for _ in range(3000):
    x = [x]
try:
    print(len(repr(x)))
except RecursionError:
    # CPython 3.12's C recursion limit is 3000 on Windows, 10000 elsewhere.
    print("RecursionError")


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
