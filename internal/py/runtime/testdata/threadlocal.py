def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))
import threading, _thread, weakref, gc
L = _thread._local
print(threading.local is L, L.__module__, L.__name__, L.__qualname__, L.__doc__, repr(L))
x = L()
x.a = 1
print(x.__dict__, x.a)
def worker(out):
    out.append(hasattr(x, "a"))
    x.a = 2
    out.append(x.__dict__)
out = []
t = threading.Thread(target=worker, args=(out,)); t.start(); t.join()
print(out, x.a, x.__dict__)
try: L(1)
except TypeError as e: print("TypeError", e)
try: L(k=1)
except TypeError as e: print("TypeError", e)
try: x.__dict__ = {}
except AttributeError as e: print("AttributeError", e)
try: del x.__dict__
except AttributeError as e: print("AttributeError", e)
try: x.missing
except AttributeError as e: print("AttributeError", e)
del x.a
print(x.__dict__)
class Sub(L):
    count = 0
    def __init__(self, v, *, k=0):
        Sub.count += 1
        self.v = v + k
    @property
    def p(self): return "prop"
s = Sub(5, k=1)
print(s.v, Sub.count, s.p)
res = []
def w2():
    res.append((s.v, Sub.count))
t = threading.Thread(target=w2); t.start(); t.join()
print(res, Sub.count)
s.__dict__["p"] = "shadow"
print(s.p)
class Bad(L):
    n = 0
    def __init__(self):
        Bad.n += 1
        if Bad.n == 2: raise ValueError("boom")
        self.ok = True
b = Bad()
def w3(o):
    try: b.ok
    except ValueError as e: o.append(("first", str(e)))
    o.append(("second", b.ok))
o3 = []
t = threading.Thread(target=w3, args=(o3,)); t.start(); t.join()
print(o3, Bad.n)
r = weakref.ref(x)
del x; gc.collect()
print(r())
print(isinstance(s, threading.local), type(s).__mro__[1:])
class WithGetattr(L):
    def __getattr__(self, n): return "fallback:" + n
print(WithGetattr().zzz)
import threading, weakref, gc
loc = threading.local()
class Obj: pass
refs = []
def w():
    o = Obj()
    loc.o = o
    refs.append(weakref.ref(o))
ts = [threading.Thread(target=w) for _ in range(5)]
for t in ts: t.start()
for t in ts: t.join()
gc.collect()
print([r() is None for r in refs])
print(hasattr(loc, "o"))
import time
class SlowInit(L):
    def __init__(self):
        time.sleep(0.01)
slow = SlowInit()
seen = []
def setget(i):
    slow.x = i
    seen.append(slow.x == i)
ts = [threading.Thread(target=setget, args=(i,)) for i in range(10)]
for t in ts: t.start()
for t in ts: t.join()
print(seen)
gone = L()
gone.v = 1
del gone
kept = L()
def touch():
    kept.v = 2
for _ in range(3):
    t = threading.Thread(target=touch); t.start(); t.join()
kept.v = 3
del kept
gc.collect()
for _ in range(3):
    t = threading.Thread(target=lambda: None); t.start(); t.join()
later = L()
later.v = 4
t = threading.Thread(target=lambda: setattr(later, "v", 5)); t.start(); t.join()
print(later.v)
