# == on nested containers and __eq__ chains nests natively: PyObject_RichCompare's C recursion guard
# raises RecursionError ("in comparison") instead of exhausting the host stack. Two distinct
# self-containing values compare without end.
def cyclic(kind):
    if kind == "list":
        a = []
        a.append(a)
    elif kind == "dict":
        a = {}
        a[1] = a
    elif kind == "tuple":
        a = ([],)
        a[0].append(a)
    elif kind == "slice":
        a = slice([])
        a.stop.append(a)
    return a


for kind in ["list", "dict", "tuple", "slice"]:
    a, b = cyclic(kind), cyclic(kind)
    try:
        print(kind, a == b)
    except RecursionError as e:
        print(kind, type(e).__name__, e)
    print(kind, a == a, a != a)
for name, f in [("list", lambda x: [x]), ("tuple", lambda x: (x,)), ("dict", lambda x: {1: x}), ("slice", lambda x: slice(x))]:
    a = b = None
    for _ in range(100):
        a, b = f(a), f(b)
    print(name, a == b, a != b)


class C:
    def __init__(self, o):
        self.o = o

    def __eq__(self, other):
        return self.o == other.o


x, y = C(None), C(None)
x.o, y.o = x, y
try:
    print(x == y)
except RecursionError as e:
    print(type(e).__name__, e)
d = {}
d[1] = d
print(d == {1: d})


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
