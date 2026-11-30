d = {1: 1, 2: 2}
for f in (lambda: [d.__setitem__(k + 10, 0) for k in d], lambda: [d.pop(k) for k in d],
          lambda: [d.__setitem__(k, 5) for k in d], lambda: list(map(lambda k: d.update({99: 1}), d.values())),
          lambda: [d.clear() for _ in d.items()]):
    d = {1: 1, 2: 2}
    try:
        print(f(), d)
    except RuntimeError as e:
        print("RuntimeError", e, d)
s = {1, 2}
try:
    for x in s:
        s.add(x + 10)
except RuntimeError as e:
    print("RuntimeError", e)
d = {1: 1}
it = iter(d)
d[2] = 2
try:
    next(it)
except RuntimeError as e:
    print("RuntimeError", e)
d = {1: 1, 2: 2}
it = iter(d)
del d[1]; d[3] = 3
try:
    print(list(it))
except RuntimeError as e:
    print("RuntimeError", e)
d = {1: 1, 2: 2}
it = iter(d)
next(it)
d[3] = 3
for _ in range(2):
    try:
        next(it)
    except RuntimeError as e:
        print("sticky", e)
del d[3]
try:
    next(it)
except RuntimeError as e:
    print("still", e)
d = {1: 1, 2: 2, 3: 3}
it = iter(d)
print(next(it))
del d[1]
d[4] = 4
del d[2]
d[5] = 5
try:
    print(list(it))
except RuntimeError as e:
    print("RuntimeError", e)
for mk in (lambda d: d.keys(), lambda d: d.values(), lambda d: d.items(), lambda d: reversed(d), lambda d: reversed(d.items())):
    d = {1: 1, 2: 2}
    it = iter(mk(d))
    print(next(it))
    d[9] = 9
    try:
        next(it)
    except RuntimeError as e:
        print("RuntimeError", e)
d = {1: 1, 2: 2, 3: 3}
it = iter(d)
next(it)
print(it.__length_hint__(), it.__reduce__()[1])
d[4] = 4
print(it.__length_hint__())
try:
    it.__reduce__()
except RuntimeError as e:
    print("reduce", e)
s = {1, 2}
it = iter(s)
next(it)
s.add(3)
s.discard(3)
try:
    next(it)
except RuntimeError as e:
    print("set sticky", e)
print(it.__length_hint__())

def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
import gc
def free_after_iterating(itf, cls):
    done = False
    class A(cls):
        def __del__(self):
            nonlocal done
            try:
                next(it)
            except StopIteration:
                pass
            done = True
    it = itf(A())
    try:
        next(it)
    except StopIteration:
        pass
    del it
    gc.collect()
    return done
print([free_after_iterating(f, dict) for f in (iter, lambda d: iter(d.keys()), lambda d: iter(d.values()), lambda d: iter(d.items()), lambda d: reversed(d.keys()))])
class D(dict): pass
dv = D(a=1).keys()
print(type(dv).__name__, list(dv), dict(dv.mapping), type(dv.mapping).__name__)
