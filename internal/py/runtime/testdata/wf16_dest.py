log = []
class D:
    def __init__(self, n): self.n = n
    def __del__(self):
        log.append("del " + self.n)
        helper()

def helper():
    log.append("helper")

def ident(a): return a
def make(n): return D(n)
def noop(a): log.append("noop")

def reassign():
    x = D("x1")
    x = ident(D("x2"))
    log.append("after reassign")
    x = noop(x)
    log.append("after noop")
reassign()
print(log); log.clear()

def overwrite_in_loop():
    x = D("l0")
    for i in range(1, 4):
        x = make("l%d" % i)
        log.append("iter %d" % i)
    log.append("end")
overwrite_in_loop()
print(log); log.clear()

def result_dropped():
    for i in range(3):
        make("r%d" % i)
        log.append("stmt %d" % i)
result_dropped()
print(log); log.clear()

def dest_is_arg():
    a = D("a0")
    a = ident(a)
    log.append("same obj")
    a = ident(D("a1"))
    log.append("replaced")
dest_is_arg()
print(log); log.clear()

def nested_dels():
    def inner(o):
        return make("from-inner")
    o = D("outer-arg")
    r = inner(o)
    log.append("inner returned")
    del o
    log.append("o deleted")
    r = None
    log.append("r cleared")
nested_dels()
print(log); log.clear()

class Raising:
    def __del__(self):
        raise ValueError("in del")
def del_raises():
    def f(r): return 1
    f(Raising())
    return "survived"
import sys
sys.stderr = open("/dev/null", "w") if False else sys.stderr
print(del_raises())

def del_calls_deep():
    class Deep:
        def __del__(self):
            log.append(deep_count(30))
    def deep_count(n): return 0 if n == 0 else 1 + deep_count(n - 1)
    def f(a, b): return b
    r = f(Deep(), 5)
    log.append(("got", r))
del_calls_deep()
print(log); log.clear()

def reg_reuse():
    out = []
    for i in range(4):
        t = (i, D("t%d" % i))
        out.append(ident(t)[0])
    log.append("loop done")
    return out
print(reg_reuse(), log); log.clear()

def exc_in_dest():
    def boom(a): raise KeyError(a)
    x = D("held")
    try:
        x = boom(x)
    except KeyError:
        log.append("caught")
    log.append("x is D: %s" % isinstance(x, D))
    x = None
    log.append("cleared")
exc_in_dest()
print(log); log.clear()

def chain_of_returns():
    def a(o): return b(o)
    def b(o): return c(o)
    def c(o): return o
    d = D("chain")
    d = a(d)
    log.append("after chain")
    d = None
    log.append("cleared")
chain_of_returns()
print(log); log.clear()

def methods():
    class M:
        def keep(self, o): self.o = o; return self
        def drop(self): self.o = None; return 1
    m = M()
    m = m.keep(D("m1"))
    log.append("kept")
    m.drop()
    log.append("dropped")
methods()
print(log); log.clear()
