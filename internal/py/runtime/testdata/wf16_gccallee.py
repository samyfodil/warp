import gc, weakref, sys

class Node:
    count = 0
    def __init__(self):
        self.me = self
        Node.count += 1
    def __del__(self):
        Node.count -= 1

def make_cycles(n):
    for _ in range(n):
        Node()

def collect_in_callee(n):
    if n == 0:
        make_cycles(10)
        return gc.collect()
    return collect_in_callee(n - 1)

Node.count = 0
r = collect_in_callee(5)
print(Node.count)

class Res:
    log = []
    def __init__(self, name): self.name = name
    def __del__(self): Res.log.append(self.name)

def arg_lifetime(a, b):
    gc.collect()
    return b
def caller():
    x = arg_lifetime(Res("a"), Res("b"))
    Res.log.append("after call")
    return x
caller()
print(Res.log)
Res.log.clear()

def local_lifetime():
    r = Res("local")
    inner()
    Res.log.append("returned from inner")
    return 1
def inner():
    gc.collect()
    Res.log.append("inner collected")
local_lifetime()
print(Res.log)
Res.log.clear()

def returns_obj():
    return Res("ret")
def drop():
    returns_obj()
    Res.log.append("dropped")
drop()
print(Res.log)
Res.log.clear()

def wr_test():
    o = Res("weak")
    w = weakref.ref(o)
    def check(): gc.collect(); return w() is not None
    a = check()
    del o
    b = w() is None
    return a, b
print(wr_test())

def collect_in_deep(n, keep):
    if n == 0:
        gc.collect()
        return keep
    r = collect_in_deep(n - 1, keep)
    return r
lst = [[i] for i in range(10)]
print(collect_in_deep(100, lst) is lst, lst[9])

def tuple_args(n):
    t = tuple(Res("t%d" % i) for i in range(n))
    return consume(*t)
def consume(*args):
    gc.collect()
    return len(args)
Res.log.clear()
print(tuple_args(3), sorted(Res.log))
Res.log.clear()

def exc_holds_frames():
    def raiser():
        x = Res("in-frame")
        raise ValueError
    try:
        raiser()
    except ValueError as ex:
        tb = ex.__traceback__
        gc.collect()
        Res.log.append("collected with tb")
        del ex, tb
    gc.collect()
    Res.log.append("end")
exc_holds_frames()
print(Res.log)
Res.log.clear()

def cycle_through_frame():
    def f():
        fr = sys._getframe()
        holder = [fr]
        fr.f_locals
        return holder
    h = f()
    gc.collect()
    return len(h)
print(cycle_through_frame())

def closures_gc():
    def mk():
        o = Res("closed")
        def f(): return o
        return f
    f = mk()
    gc.collect()
    Res.log.append("alive")
    del f
    Res.log.append("deleted")
closures_gc()
print(Res.log)
Res.log.clear()

def many_calls_alloc():
    total = 0
    for i in range(3000):
        total += len(make_list(i))
        if i % 500 == 0:
            gc.collect()
    return total
def make_list(i): return [i, [i], (i, str(i))]
print(many_calls_alloc())

def gc_with_gen():
    def g():
        r = Res("gen-local")
        yield 1
        gc.collect()
        yield 2
    it = g()
    next(it)
    gc.collect()
    Res.log.append("mid")
    next(it)
    del it
    Res.log.append("end")
gc_with_gen()
print(Res.log)
