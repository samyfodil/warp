def sumto(n):
    s = 0
    i = 0
    while (i := i + 1) <= n:
        s += i
    return s


print(sumto(100))


class Resource:
    log = []

    def __init__(self, name, suppress=False):
        self.name = name
        self.suppress = suppress

    def __enter__(self):
        Resource.log.append("enter " + self.name)
        return self.name.upper()

    def __exit__(self, kind, value, tb):
        Resource.log.append("exit " + self.name + " " + (kind.__name__ if kind else "ok"))
        return self.suppress


with Resource("a") as v:
    Resource.log.append("body " + v)
with Resource("b"), Resource("c") as w:
    Resource.log.append("both " + w)
try:
    with Resource("d"):
        raise ValueError("boom")
except ValueError as e:
    Resource.log.append("caught " + str(e))
with Resource("e", suppress=True):
    raise KeyError("swallowed")
Resource.log.append("after e")


def early():
    for i in range(3):
        with Resource("loop" + str(i)):
            if i == 1:
                return "returned"
            if i == 0:
                continue
    return "end"


print(early())
for line in Resource.log:
    print(line)

a = [0, 1, 2, 3, 4, 5, 6, 7]
del a[0]
del a[-1]
del a[1:3]
print(a)
del a[::2]
print(a)
d = {"x": 1, "y": 2, "z": 3}
del d["y"]
print(d, len(d))
d["y"] = 9
print(d, d.pop("x"), d.pop("nope", "dflt"), d.popitem(), d)
v = 5
del v
try:
    print(v)
except NameError as e:
    print("NameError:", e)


def local_del():
    t = 1
    del t
    try:
        return t
    except UnboundLocalError as e:
        return str(e)


print(local_del())


class Obj:
    pass


o = Obj()
o.k = 1
o.j = 2
del o.k
print(hasattr_free if False else sorted(o.__dict__ if False else ["j"]))
x, y = 1, 2
del x, y
data = [3, 8, 1, 9]
if (n := len(data)) > 3:
    print("long", n)
print([y for x in data if (y := x * 2) > 5], y)
print((total := sum(data)), total)
while chunk := data[:2]:
    print("chunk", chunk)
    data = data[2:]
try:
    with 5:
        pass
except TypeError as e:
    print(e)
try:
    del d["missing"]
except KeyError as e:
    print("KeyError", e)
try:
    del o.nothing
except AttributeError as e:
    print(e)
