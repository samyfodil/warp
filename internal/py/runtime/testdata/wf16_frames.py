import sys

def names(f, n=8):
    out = []
    while f is not None and n:
        out.append(f.f_code.co_name)
        f = f.f_back
        n -= 1
    return out

def leaf():
    return names(sys._getframe())

def mid():
    return leaf()

def top():
    return mid()

print(top()[:4])

def lineno_diff(f):
    return f.f_lineno - f.f_code.co_firstlineno

def lf():
    f = sys._getframe(1)
    return lineno_diff(f)

def lcaller():
    x = 1
    return lf()
print(lcaller())

def locs_leaf():
    return sorted(sys._getframe(1).f_locals.items())
def locs_caller(a, b=2):
    c = a + b
    return locs_leaf()
print(locs_caller(5))

def globals_leaf():
    return sys._getframe().f_globals is globals(), sys._getframe(1).f_globals["__name__"]
print(globals_leaf())

def chain_depth():
    n = 0
    f = sys._getframe()
    while f:
        n += 1
        f = f.f_back
    return n
def cd1(k):
    return chain_depth() if k == 0 else cd1(k - 1)
base = chain_depth()
print(cd1(10) - base, cd1(100) - base)

def frame_identity():
    f = sys._getframe()
    return f, f.f_back
def fi_caller():
    mine = sys._getframe()
    f, back = frame_identity()
    return back is mine
print(fi_caller())

saved = []
def save_frame():
    saved.append(sys._getframe())
def user():
    v = 42
    save_frame()
    v = 43
    return v
user()
print(saved[0].f_back.f_code.co_name, saved[0].f_back.f_locals.get("v"))

def modify_locals():
    x = 1
    sys._getframe().f_locals["x"] = 5
    return x
print(modify_locals())

def f_trace_leaf():
    return sys._getframe(1).f_trace
print(f_trace_leaf())

def lasti_leaf():
    return sys._getframe(1).f_lasti > 0
def lasti_caller():
    return lasti_leaf()
print(lasti_caller())

import traceback
def tb_leaf():
    return [fs.name for fs in traceback.extract_stack()][-3:]
def tb_mid(): return tb_leaf()
def tb_top(): return tb_mid()
print(tb_top())

def getframe_depth_error():
    try:
        sys._getframe(10000)
    except ValueError as ex:
        return "ValueError"
print(getframe_depth_error())

def counted(n, f=None):
    if n == 0:
        return len(names(sys._getframe(), 1000))
    return counted(n - 1)
print(counted(50) - counted(0))

class K:
    def m(self):
        return names(sys._getframe())[:3]
    @classmethod
    def c(cls):
        return names(sys._getframe())[:3]
    @staticmethod
    def s():
        return names(sys._getframe())[:3]
    def viaK(self):
        return self.m(), self.c(), self.s()
print(K().viaK())

def code_flags():
    return sys._getframe().f_code.co_flags & 0x20
print(code_flags())
def gen():
    yield sys._getframe().f_code.co_name
    yield names(sys._getframe())[:2]
print(list(gen()))

def f_back_after_return():
    def inner():
        return sys._getframe()
    fr = inner()
    return fr.f_back is sys._getframe(), fr.f_code.co_name
print(f_back_after_return())

def keep_alive():
    def inner(v):
        return sys._getframe()
    frs = [inner(i) for i in range(3)]
    return [f.f_locals["v"] for f in frs]
print(keep_alive())
