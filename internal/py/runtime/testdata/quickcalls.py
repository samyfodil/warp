import sys
import threading
import traceback

# Calls run inline, one in another: results, recursion, the recursion limit.
def fib(n):
    if n < 2:
        return n
    return fib(n - 1) + fib(n - 2)
print(fib(20))

def down(n):
    return down(n + 1)
try:
    down(0)
except RecursionError as e:
    print("RecursionError", type(e).__name__)
print(fib(10))

# An exception out of inline frames: its traceback names each, and a handler further out takes it.
def c3(x):
    return 1 // x
def c2(x):
    return c3(x)
def c1(x):
    return c2(x)
def outer():
    try:
        return c1(0)
    except ZeroDivisionError:
        return [(f.name, f.line) for f in traceback.extract_tb(sys.exc_info()[2])]
print(outer())
try:
    c1(0)
except ZeroDivisionError as e:
    tb = e.__traceback__
    names = []
    while tb:
        names.append(tb.tb_frame.f_code.co_name)
        tb = tb.tb_next
    print(names)

# A local's last reference goes at the return, before the caller goes on.
log = []
class D:
    def __init__(self, k):
        self.k = k
    def __del__(self):
        log.append(("del", self.k))
def make(k):
    d = D(k)
    return k
def caller(n):
    for i in range(n):
        log.append(("got", make(i)))
caller(3)
print(log)

# Frames of inline calls are real frames.
def where():
    f = sys._getframe(1)
    return f.f_code.co_name, f.f_lineno - f.f_code.co_firstlineno
def asks():
    x = 1
    return where()
print(asks())

class P:
    def __init__(self):
        self.a = 5
    def get(self):
        return self.a
    def twice(self):
        return self.get() + self.get()
def methods(n):
    p = P()
    t = 0
    for i in range(n):
        t = t + p.twice()
    return t
print(methods(10))

# Calls the interpreter takes: closures, generators, defaults, keywords, builtins.
def mk(k):
    def inner(x):
        return x + k
    return inner
add3 = mk(3)
def gen(n):
    for i in range(n):
        yield i
def dflt(a, b=10):
    return a + b
def mixed(n):
    out = []
    for i in range(n):
        out.append(add3(i))
        out.append(sum(gen(i)))
        out.append(dflt(i))
        out.append(dflt(a=i, b=1))
        out.append(len(out))
    return out
print(mixed(4))

# Counts of what a call moves.
class B:
    pass
b = B()
def rc(o):
    return sys.getrefcount(o)
def rcs():
    return [rc(b) for _ in range(3)], sys.getrefcount(b)
print(rcs())

# A tracer installed inside an inline call sees the calls after it, not a call of the frame it is in.
events = []
def tracer(frame, event, arg):
    if frame.f_code.co_name in ("traced", "starts", "after"):
        events.append((frame.f_code.co_name, event))
    return None
def starts():
    sys.settrace(tracer)
    return 1
def after():
    return 2
def traced():
    a = starts()
    b = after()
    return a + b
print(traced())
sys.settrace(None)
print(events)

# Threads switching while calls run inline.
def work(n):
    t = 0
    for i in range(n):
        t = t + fib(5)
    return t
res = []
ts = [threading.Thread(target=lambda: res.append(work(3000))) for _ in range(4)]
for t in ts:
    t.start()
for t in ts:
    t.join()
print(res)
