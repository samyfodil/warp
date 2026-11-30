import sys

log = []
class D:
    def __init__(self, n): self.n = n
    def __del__(self): log.append(self.n)

def take(a, b): log.append("in take")
def passes():
    take(D("a1"), D("b1"))
    log.append("after take")
passes()
print(log); log.clear()

def ret_arg(a): return a
def keeps():
    x = ret_arg(D("k"))
    log.append("holding")
    x = None
    log.append("dropped")
keeps()
print(log); log.clear()

def nested(n):
    d = D("n%d" % n)
    if n:
        nested(n - 1)
    log.append("ret%d" % n)
nested(3)
print(log); log.clear()

def exc_callee():
    d = D("exc-local")
    raise ValueError
def exc_caller():
    try:
        exc_callee()
    except ValueError:
        log.append("handler")
    log.append("after handler")
exc_caller()
print(log); log.clear()

def exc_ref_kept():
    try:
        exc_callee()
    except ValueError as ex:
        saved = ex
    log.append("saved")
    del saved
    log.append("deleted")
exc_ref_kept()
print(log); log.clear()

def star_args(*a, **k): log.append(("star", len(a), len(k)))
def call_star():
    star_args(D("s1"), D("s2"), x=D("s3"))
    log.append("done")
call_star()
print(log); log.clear()

def default_obj(x=D("default")): return 1
default_obj(); default_obj()
print(log)

def tuple_ret():
    return D("t1"), D("t2")
def unpack():
    a, b = tuple_ret()
    log.append("unpacked")
    del a
    log.append("del a")
unpack()
print(log); log.clear()

def getrc():
    o = object()
    base = sys.getrefcount(o)
    def f(x): return sys.getrefcount(x)
    inside = f(o)
    return inside - base
print(getrc())

def rc_loop():
    o = []
    base = sys.getrefcount(o)
    def f(a, b, c): return a
    for _ in range(100):
        f(o, o, o)
    return sys.getrefcount(o) - base
print(rc_loop())

def rc_exc():
    o = []
    base = sys.getrefcount(o)
    def f(a):
        raise ValueError
    for _ in range(50):
        try: f(o)
        except ValueError: pass
    return sys.getrefcount(o) - base
print(rc_exc())

def rc_closure():
    o = []
    base = sys.getrefcount(o)
    def mk(x):
        def g(): return x
        return g
    for _ in range(20):
        mk(o)()
    return sys.getrefcount(o) - base
print(rc_closure())

def rc_ret():
    o = []
    base = sys.getrefcount(o)
    def f(x): return x
    for _ in range(20):
        r = f(f(f(o)))
    del r
    return sys.getrefcount(o) - base
print(rc_ret())

def rc_kw():
    o = []
    base = sys.getrefcount(o)
    def f(a, b=None, *, c=None): return a
    for _ in range(20):
        f(o, c=o)
        f(o, o)
        f(a=o)
    return sys.getrefcount(o) - base
print(rc_kw())

def revive():
    saved = []
    class R:
        def __del__(self): saved.append(self)
    def f(x): pass
    f(R())
    log.append(len(saved))
    saved.clear()
    log.append("cleared")
revive()
print(log); log.clear()

def self_ref_arg(n):
    a = []
    a.append(a)
    def f(x): return len(x)
    for _ in range(n): f(a)
    return sys.getrefcount(a) - 3
print(self_ref_arg(10))
