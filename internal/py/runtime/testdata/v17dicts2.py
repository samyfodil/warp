# Dict subscripts and stores with str and int keys at hot sites: keys equal but not identical (built at
# run time), big ints, negative ints, True/1/1.0, tombstones after deletes, resizes, augmented
# assignment, missing keys, many threads on one dict, and dicts of every size.
import threading


def get(d, k):
    return d[k]


def put(d, k, v):
    d[k] = v


def aug(d, k):
    d[k] += 1
    return d[k]


def mkkey(i):
    return "key" + str(i)


d = {mkkey(i): i for i in range(50)}
for _ in range(300):
    for i in (0, 7, 49):
        get(d, "key%d" % i)
print([get(d, "".join(["k", "ey", str(i)])) for i in range(50)][::7])
print(sum(get(d, mkkey(i)) for i in range(50)))

# int keys: negative, big, bool, float, equal ints from different computations
di = {i: i * 2 for i in range(-5, 40)}
di[2 ** 62] = "big62"
di[2 ** 64] = "big64"
di[-(2 ** 63)] = "minint"
for _ in range(300):
    get(di, 3)
    get(di, -5)
print(get(di, 2 ** 62), get(di, 2 ** 64), get(di, -(2 ** 63)), get(di, 3.0), get(di, True), get(di, 10 ** 2 // 100 * 5), get(di, -5))
for k in (2 ** 63, 41, -6, 1.5, "3", None, (3,)):
    try:
        print(get(di, k))
    except KeyError as e:
        print("KeyError", e)
put(di, True, "t")
put(di, 1.0, "f")
put(di, 2 ** 64, "big64b")
print(di[1], di[2 ** 64], len(di))

# deletes leave tombstones; lookups past them, reinserts
dd = {}
for i in range(100):
    put(dd, i, i)
for i in range(0, 100, 2):
    del dd[i]
print(sum(get(dd, i) for i in range(1, 100, 2)), len(dd))
for i in range(0, 100, 2):
    try:
        get(dd, i)
    except KeyError:
        pass
for i in range(0, 100, 4):
    put(dd, i, -i)
print(len(dd), sum(dd.values()), list(dd)[:6], list(dd)[-3:])

# resize in the middle of a loop of stores; the dict is read through the same site afterward
grow = {}
for i in range(2000):
    put(grow, "g%d" % i, i)
    if i % 500 == 499:
        print(len(grow), get(grow, "g%d" % (i - 3)))
print(sum(get(grow, "g%d" % i) for i in range(2000)))

# augmented assignment, defaults and missing keys
cnt = {}
for w in "the quick brown fox jumps over the lazy dog the end".split() * 40:
    try:
        aug(cnt, w)
    except KeyError:
        cnt[w] = 1
print(sorted(cnt.items())[:4], cnt["the"])

# tuples, frozensets and None as keys; unhashable keys
dt = {(1, 2): "t12", None: "none", frozenset([1]): "fs", (1, (2, 3)): "nested", "": "empty", b"b": "bytes", 1.5: "float"}
for _ in range(300):
    get(dt, (1, 2))
print([get(dt, k) for k in ((1, 2), None, frozenset([1]), (1, (2, 3)), "", b"b", 1.5)])
for k in ([1], {1: 2}, {1}, (1, [2])):
    for f in (lambda: get(dt, k), lambda: put(dt, k, 1)):
        try:
            f()
        except TypeError as e:
            print("TypeError", e)

# the dict being the instance __dict__ of an object, the module globals, a class namespace copy
class O:
    pass


o = O()
for i in range(20):
    put(o.__dict__, "a%d" % i, i)
print(o.a7, get(o.__dict__, "a19"), len(vars(o)))
o.__dict__["a7"] = "changed"
print(o.a7)
put(globals(), "gname", 5)
print(gname, get(globals(), "gname"))

# sizes 0..40: a dict of each size read at each key
for n in range(41):
    x = {i: i for i in range(n)}
    assert all(get(x, i) == i for i in range(n))
    for i in range(n):
        put(x, i, -i)
    assert all(x[i] == -i for i in range(n)), n
print("sizes ok")

# unicode keys: equal after normalization differs, astral, surrogates
du = {"é": 1, "é": 2, "𝔘": 3, "\ud800": 4, "ß": 5, "SS": 6}
print([get(du, k) for k in ("é", "é", "𝔘", "\ud800", "ß", "SS")], len(du))

# threads hammering one dict through the same sites; totals are exact
shared = {i: 0 for i in range(8)}
lock = threading.Lock()


def worker(w):
    for i in range(3000):
        k = (i + w) % 8
        with lock:
            shared[k] = get(shared, k) + 1


ts = [threading.Thread(target=worker, args=(w,)) for w in range(4)]
for t in ts:
    t.start()
for t in ts:
    t.join()
print(sum(shared.values()), sorted(set(shared.values())))


# unlocked readers and a writer thread on separate keys
data = {i: i for i in range(100)}
errs = []


def reader():
    try:
        for _ in range(3000):
            for k in (0, 50, 99):
                if get(data, k) != k:
                    errs.append(k)
    except Exception as e:
        errs.append(repr(e))


def writer():
    for i in range(1000):
        put(data, 1000 + i, i)
        if i % 3 == 0:
            del data[1000 + i]


ts = [threading.Thread(target=reader) for _ in range(3)] + [threading.Thread(target=writer)]
for t in ts:
    t.start()
for t in ts:
    t.join()
print(errs, len(data))
