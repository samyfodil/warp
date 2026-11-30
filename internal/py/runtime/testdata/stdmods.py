def acc(n):
    s = 0
    for i in range(n):
        s += i % 7 * 3
    return s


print(acc(70))
import heapq

h = []
for x in [5, 1, 8, 3, 9, 2, 7]:
    heapq.heappush(h, x)
print(h, heapq.heappop(h), h)
print(heapq.heapreplace(h, 6), h, heapq.heappushpop(h, 0), heapq.heappushpop(h, 10), h)
data = [9, 4, 7, 1, 8, 2, 6, 3, 5, 0]
heapq.heapify(data)
print(data, [heapq.heappop(data) for _ in range(len(data))])
print(heapq.nlargest(3, [5, 1, 9, 3]), heapq.nsmallest(2, ["bb", "a", "ccc"], key=len))
pairs = [(2, "b"), (1, "a"), (3, "c")]
heapq.heapify(pairs)
print(pairs[0])
try:
    heapq.heappop([])
except IndexError as e:
    print("IndexError:", e)
import bisect

a = [1, 3, 3, 5, 7]
print(bisect.bisect_left(a, 3), bisect.bisect_right(a, 3), bisect.bisect(a, 4), bisect.bisect(a, 3, 0, 2))
bisect.insort(a, 4)
bisect.insort_left(a, 3)
print(a, bisect.bisect([(1, "x"), (5, "y")], (3, "z")), bisect.bisect_left(["a", "ccc"], 2, key=len))
names = ["bob", "al"]
bisect.insort(names, "carla", key=len)
print(names)
import copy


class Node:
    def __init__(self, v, kids):
        self.v, self.kids = v, kids


n = Node(1, [Node(2, []), [3, 4]])
s = copy.copy(n)
d = copy.deepcopy(n)
print(s.kids is n.kids, d.kids is n.kids, d.kids[0].v, d.kids[1], type(d).__name__)
nested = [[1, 2], {"k": [3]}, (4, [5])]
dc = copy.deepcopy(nested)
dc[0].append(9)
dc[1]["k"].append(9)
dc[2][1].append(9)
print(nested, dc, copy.copy(nested)[0] is nested[0])
cyc = [1]
cyc.append(cyc)
cc = copy.deepcopy(cyc)
print(cc[1] is cc, cc[1] is cyc)
t = (1, 2, "x")
print(copy.deepcopy(t) is t, copy.copy({1, 2}), copy.copy({"a": 1}))


class Custom:
    def __init__(self):
        self.x = 1

    def __copy__(self):
        return "copied"

    def __deepcopy__(self, memo):
        return "deep"


print(copy.copy(Custom()), copy.deepcopy([Custom()]))
import random

random.seed(42)
print([random.random() for _ in range(3)])
print([random.randint(1, 100) for _ in range(5)], random.randrange(10), random.randrange(5, 50, 5), random.randrange(10, 0, -3))
print(random.choice("abcdef"), random.getrandbits(8), random.getrandbits(70), random.getrandbits(0))
deck = list(range(10))
random.shuffle(deck)
print(deck, random.sample(range(100), 5), random.sample("abcdefghij", 3), sorted(random.sample(range(1000), 30))[:5])
print(round(random.uniform(1, 2), 6))
random.seed("hello")
print(random.random(), random.randint(0, 10))
random.seed(2**80 + 12345)
print(random.random())
random.seed(0)
print(random.random(), random.randrange(2**70))
random.seed(-7)
print(random.random())
for bad in [lambda: random.randrange(0), lambda: random.randrange(5, 5), lambda: random.choice([]), lambda: random.sample([1], 2)]:
    try:
        bad()
    except (ValueError, IndexError) as e:
        print(type(e).__name__ + ":", e)
import time

t0 = time.perf_counter()
time.sleep(0.01)
print(time.perf_counter() - t0 >= 0.005, time.time() > 1.6e9, isinstance(time.time_ns(), int), time.monotonic() >= 0)
