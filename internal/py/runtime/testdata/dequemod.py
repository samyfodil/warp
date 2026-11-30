import copy
import pickle
from collections import deque, defaultdict, OrderedDict, Counter


def err(f, *a, **k):
    try:
        return f(*a, **k)
    except Exception as e:
        return "%s: %s" % (type(e).__name__, e)


d = deque(range(5))
print(d, len(d), d[0], d[-1], d.maxlen, bool(deque()), list(reversed(d)), 3 in d, 9 in d)
d.append(5); d.appendleft(-1); d.extend([6, 7]); d.extendleft([-2, -3])
print(d, d.pop(), d.popleft(), d)
d.rotate(2); print(d); d.rotate(-3); print(d); d.rotate(0); d.rotate(100); print(d)
d.insert(2, "x"); d.insert(-1, "y"); d.insert(100, "z"); d.insert(-100, "w"); print(d)
d.remove("x"); print(d, d.index("y"), d.index(3, 2), d.index(3, -8, -1), d.count(3))
print(err(d.index, 99), err(d.remove, 99), err(d.index), err(d.index, 1, 2, 3, 4), err(d.index, 1, "a"))
d.reverse(); print(d)
del d[0]; del d[-1]; d[1] = "set"; print(d, err(lambda: d[50]), err(lambda: d["a"]), err(lambda: d[1:2]))
print(err(d.__setitem__, -50, 1), err(d.__delitem__, 50), d.__getitem__(-1), d[True])
e = deque([1, 2, 3], maxlen=3)
e.append(4); print(e); e.appendleft(0); print(e); e.extend([7, 8]); print(e); e.extendleft([-1]); print(e)
print(err(e.insert, 0, 1), e.maxlen, err(setattr, e, "maxlen", 5))
z = deque([1, 2], maxlen=0); z.append(1); z.extend(iter([1, 2])); print(z, len(z))
print(deque("abc", 2), deque(maxlen=None), err(deque, [], -1), err(deque, [], "x"), err(deque, [], 2**70), err(deque, 1, 2, 3), err(deque, nope=1))
print(deque(iterable=[1], maxlen=4), err(deque, [1], iterable=[2]))
s = deque([1, 2]); s.extend(s); print(s); s.extendleft(s); print(s)
s += [9]; print(s); s *= 2; print(s, s * 0, 2 * deque([1]), deque([1]) * -1)
print(deque([1, 2]) + deque([3]), err(lambda: deque([1]) + [2]), err(lambda: [2] + deque([1])), err(lambda: deque([1]) * 1.5))
print(err(lambda: 1.5 * deque([1])), err(lambda: deque([1]) - deque([1])))
m = deque([1], maxlen=3); print(m * 5, deque([1, 2], maxlen=3) * 3)
print(deque([1, 2]) == deque([1, 2]), deque([1, 2]) != deque([1]), deque([1, 2]) < deque([1, 3]), deque([1]) <= deque([1]),
      deque([2]) > deque([1, 5]), deque([1, 2]) >= deque([1, 2, 0]), deque([1]) == [1], err(lambda: deque([1]) < [1]))
print(err(hash, deque()), deque.__hash__)
r = deque([1]); r.append(r); print(r, repr(deque([], maxlen=2)))
it = iter(deque([1, 2, 3]))
print(type(it).__name__, type(it).__module__, it.__length_hint__(), next(it), it.__length_hint__(), list(it), it.__length_hint__())
dd = deque([1, 2, 3]); it = iter(dd); next(it); dd.append(4)
print(err(next, it), err(next, it))
it = reversed(dd); print(type(it).__name__, next(it), list(it))
it = reversed(dd); dd.pop(); print(err(next, it))
mut = deque([1, 2, 3])


class Bad:
    def __eq__(self, other):
        mut.append(0)
        return False


print(err(mut.count, Bad()), err(mut.index, Bad()), err(mut.remove, Bad()), err(mut.__contains__, Bad()))
DI = type(iter(deque()))
print(list(DI(deque([1, 2, 3]), 1)), list(type(reversed(deque()))(deque([1, 2, 3]), 2)), err(DI, [1]), err(DI))
print(iter(deque([5, 6])).__reduce__()[1][1], err(type, "X", (DI,), {}))
c = deque([1, [2]], maxlen=5)
c2 = copy.copy(c); c3 = copy.deepcopy(c); c4 = c.copy()
print(c2, c3, c4, c2[1] is c[1], c3[1] is c[1], type(c4).__name__)
print(c.__reduce__()[:2], deque([1]).__reduce__()[:2], list(c.__reduce__()[3]))
print(pickle.loads(pickle.dumps(c)), pickle.loads(pickle.dumps(deque("ab"))))


class D(deque):
    pass


x = D([1, 2], 4)
x.attr = 5
print(x, type(x.copy()).__name__, type(x + deque([3])).__name__, type(copy.copy(x)).__name__, x.__reduce__()[2])
y = pickle.loads(pickle.dumps(x)); print(y, type(y).__name__, y.attr, isinstance(x, deque))


class E(deque):
    def __init__(self, it, extra):
        super().__init__(it)
        self.extra = extra


print(err(E([1], 2).copy))
print(deque[int], deque.__class_getitem__(str), deque([1, 2, 3]).__sizeof__() > 0)
print(err(deque.append), err(deque().append), err(deque().append, 1, 2), err(deque().pop, 1), err(deque.append, [], 1))
print(err(deque().rotate, 1, 2), err(deque([1]).rotate, "a"), err(deque().insert, 1))
big = deque()
for i in range(10000):
    big.append(i)
for i in range(9990):
    big.popleft()
print(list(big), len(big))
for i in range(1000):
    big.appendleft(i)
print(big[0], big[-1], len(big), big[500])

f = defaultdict(list)
f["a"].append(1)
f["b"]
print(f, f.default_factory, dict(f), vars(f) if hasattr(f, "__dict__") else "no dict", len(f))
print(defaultdict(), defaultdict(None, {1: 2}), defaultdict(int, a=1), err(defaultdict, 5), err(defaultdict().__getitem__, "k"))
g = defaultdict(int, {"x": 1})
print(g.copy(), copy.copy(g), copy.deepcopy(g), type(g.copy()).__name__, g.__reduce__()[:4], list(g.__reduce__()[4]))
print(pickle.loads(pickle.dumps(g)), g | {"y": 2}, {"z": 3} | g, type(g | {}).__name__, type({} | g).__name__)
g |= {"w": 4}; print(g, err(lambda: g | 5))
g.default_factory = str; print(g["new"] == "", g.default_factory)
del g.default_factory; print(g.default_factory, err(g.__getitem__, "zz"))
h = defaultdict(); h.default_factory = h.copy; print(repr(h).split(" of ")[0])
print(defaultdict[str, int], isinstance(f, dict))


class DD(defaultdict):
    def __missing__(self, key):
        return "custom"


print(DD(int)["q"], DD(int), type(DD(int).copy()).__name__)


class Store(defaultdict):
    def __setitem__(self, k, v):
        super().__setitem__(k, v * 2)


st = Store(lambda: 21)
print(st["a"], dict(st), repr(st).startswith("Store(<function <lambda> at "))
print(OrderedDict(a=1, b=2), type(OrderedDict()).__module__, Counter("hello").most_common(2))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
