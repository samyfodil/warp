from collections import defaultdict, Counter, OrderedDict, deque, namedtuple


def mul(n):
    p = 1
    for i in range(1, n):
        p = p * 2 % 1000003
    return p


print(mul(100))
dd = defaultdict(list)
for k, v in [("a", 1), ("b", 2), ("a", 3)]:
    dd[k].append(v)
print(dd, dd["a"], len(dd), dict(dd), isinstance(dd, dict), dd.default_factory)
counts = defaultdict(int)
for ch in "mississippi":
    counts[ch] += 1
print(sorted(counts.items()), defaultdict(None)["x"] if False else "skip")
try:
    defaultdict(None)["missing"]
except KeyError as e:
    print("KeyError", e)
c = Counter("abracadabra")
print(c, c["a"], c["zz"], c.most_common(2), sorted(c.elements())[:5], c.total())
c.update("aaz")
c.subtract({"b": 1})
print(c.most_common(3), Counter(a=2, b=1) + Counter(a=1, c=5), Counter(a=3) - Counter(a=1, b=2), Counter(a=1) | Counter(a=4), Counter(a=3, b=1) & Counter(a=1))
print(Counter(), Counter([1, 1, 2]), dict(Counter("aab")), list(Counter("ba")))
od = OrderedDict()
od["x"] = 1
od["y"] = 2
od["z"] = 3
od.move_to_end("x")
print(od, list(od), od.popitem(), od.popitem(last=False), od)
od["w"] = 0
od.move_to_end("w", last=False)
print(od, od == OrderedDict(w=0, z=3), OrderedDict(a=1, b=2) == OrderedDict(b=2, a=1), OrderedDict(a=1, b=2) == {"b": 2, "a": 1}, OrderedDict())
dq = deque([1, 2, 3])
dq.append(4)
dq.appendleft(0)
print(dq, len(dq), dq.pop(), dq.popleft(), dq, dq[0], dq[-1], 2 in dq, list(reversed(dq)))
dq.rotate(1)
print(dq)
dq.rotate(-2)
dq.extend([7, 8])
dq.extendleft([9])
print(dq, dq.count(7), dq.index(8))
bounded = deque(maxlen=3)
for i in range(6):
    bounded.append(i)
print(bounded, bounded.maxlen, deque("ab") == deque("ab"), bool(deque()))
try:
    deque().pop()
except IndexError as e:
    print(e)
Point = namedtuple("Point", "x y")
p = Point(1, y=2)
print(p, p.x, p.y, p[0], p == (1, 2), tuple(p), p._asdict(), p._replace(x=9), Point._make([5, 6]), Point._fields, isinstance(p, tuple))
x, y = p
print(x + y, len(p), {p: "hit"}[(1, 2)], sorted([Point(2, 1), Point(1, 5)]))
Color = namedtuple("Color", ["r", "g", "b"], defaults=[0])
print(Color(1, 2), Color(1, 2, 3))
try:
    Point(1)
except TypeError as e:
    print(e)


class Loud(Counter):
    def shout(self):
        return [k.upper() for k, _ in self.most_common()]


print(Loud("aab").shout())
