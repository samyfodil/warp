# Keyword calls of builtins share the thread's argument stacks and keyword maps: nested and
# re-entered calls, raises out of them, generators and threads must each see their own arguments.
import threading


def depth_key(x):
    # A key that makes keyword builtin calls of its own while the outer call's arguments are live.
    inner = sorted([x, -x, 2 * x], key=lambda y: max(y, -y, key=abs), reverse=True)
    return max(inner[0], inner[-1], key=None) - min(1, 2, key=lambda z: -z)


print(sorted([3, -1, 2, -5], key=depth_key, reverse=False))
print(max([1, 7, 3], key=lambda v: min(v, 10 - v, key=abs), default=0))


class Out:
    def __init__(self):
        self.parts = []

    def write(self, s):
        self.parts.append(sorted(s.split(sep=","), key=len, reverse=True))


o = Out()
print("a,bbb", "cc", sep=",", end=",dd\n", file=o)
print(o.parts)


def boom(v):
    if v == 2:
        raise ValueError("key failed at %d" % v)
    return v


for attempt in range(3):
    try:
        sorted([1, 2, 3], key=boom, reverse=True)
    except ValueError as e:
        print(type(e).__name__, e, e.__traceback__.tb_next.tb_frame.f_code.co_name)
    print(max(4, 9, 6, key=lambda v: -v), int("101", base=2))

for bad in (lambda: max(1, 2, nope=1), lambda: sorted([], bogus=True), lambda: print("x", flush=1, spam=2),
            lambda: int("7", bad=3), lambda: "{a}".format(b=1)):
    try:
        bad()
    except (TypeError, KeyError, ValueError) as e:
        print(type(e).__name__, e)
print(max(5, 2, key=None), sorted("cab", reverse=True))


def gen():
    for i in range(4):
        yield max(i, 3 - i, key=lambda v: (v * 7) % 5)


print(sorted(gen(), key=lambda v: -v, reverse=False))


class Fmt:
    def __format__(self, spec):
        return "{x}-{y}".format(y=spec or "none", x=sorted("zyx", key=ord, reverse=True)[0])


print("{a}|{b:q}|{c}".format(c=1, a=Fmt(), b=Fmt()))

names = ["alpha", "beta", "gamma"]


class Obj:
    alpha, beta, gamma = 1, 2, 3


ob = Obj()
total = 0
for i in range(300):
    name = "".join([names[i % 3][:2], names[i % 3][2:]])
    total += getattr(ob, name)
    if hasattr(ob, name + "x") or not hasattr(ob, name):
        print("bad hasattr", name)
    s = names[(i + 1) % 3][:1]
    s += names[(i + 1) % 3][1:]
    total += getattr(ob, s, 100)
print(total)

results = {}


def worker(k):
    acc = []
    lk = threading.Lock()
    for i in range(200):
        lk.acquire(blocking=True, timeout=1)
        acc.append(max(i, k, key=lambda v: (v * k) % 7))
        acc.append(sorted([i, k, i ^ k], key=lambda v: -v, reverse=True)[0])
        lk.release()
    results[k] = sum(acc)


ts = [threading.Thread(target=worker, args=(k,)) for k in range(1, 5)]
for t in ts:
    t.start()
for t in ts:
    t.join()
print(sorted(results.items()))
