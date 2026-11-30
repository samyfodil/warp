import sys, threading

sys.setswitchinterval(1e-6)

def fib(n):
    return n if n < 2 else fib(n - 1) + fib(n - 2)

def chain(n, acc):
    if n == 0:
        return acc
    return chain(n - 1, acc + n)

def raises(n):
    if n == 0:
        raise KeyError(n)
    return raises(n - 1)

results = {}
def worker(i):
    try:
        t = 0
        for k in range(30):
            t += fib(8) + chain(40, 0)
            try:
                raises(5 + (i + k) % 4)
            except KeyError:
                t += 1
        results[i] = t
    except BaseException as ex:
        results[i] = repr(ex)

ts = [threading.Thread(target=worker, args=(i,)) for i in range(6)]
for t in ts: t.start()
for t in ts: t.join()
print(sorted(results.items()))

lock = threading.Lock()
shared = []
def deep(n, tag):
    if n == 0:
        with lock:
            shared.append(tag)
        return tag
    return deep(n - 1, tag)
def worker2(i):
    for k in range(20):
        assert deep(60, i) == i
ts = [threading.Thread(target=worker2, args=(i,)) for i in range(4)]
for t in ts: t.start()
for t in ts: t.join()
print(len(shared), sorted(set(shared)))

import sys
def frames_in_thread(out, i):
    def l3(): return [f.f_code.co_name for f in iter_frames(sys._getframe())][:3]
    def l2(): return l3()
    def l1(): return l2()
    out[i] = [l1() for _ in range(20)][-1]
def iter_frames(f):
    while f:
        yield f
        f = f.f_back
out = {}
ts = [threading.Thread(target=frames_in_thread, args=(out, i)) for i in range(4)]
for t in ts: t.start()
for t in ts: t.join()
print(sorted(out.items()))

def rec_err(i, out):
    def r(n): return r(n + 1)
    try:
        r(0)
    except RecursionError:
        out[i] = "recerr"
out = {}
ts = [threading.Thread(target=rec_err, args=(i, out)) for i in range(3)]
for t in ts: t.start()
for t in ts: t.join()
print(sorted(out.items()))

ev = threading.Event()
box = []
def blocker():
    def inner(n):
        if n == 0:
            ev.wait()
            return "released"
        return inner(n - 1)
    box.append(inner(30))
t = threading.Thread(target=blocker)
t.start()
for _ in range(1000):
    fib(3)
ev.set()
t.join()
print(box)

def exc_in_thread():
    def f(n):
        if n == 0: raise ValueError("in thread")
        return f(n - 1)
    try:
        f(10)
    except ValueError as e:
        box.append(str(e))
t = threading.Thread(target=exc_in_thread)
t.start(); t.join()
print(box)
