import sys, types

x = "module"

def read_x():
    return x

def call_read():
    return [read_x() for _ in range(3)]

ns1 = {"x": "ns1"}
ns2 = {"x": "ns2", "__builtins__": {"len": lambda o: -1}}
exec("def read_x():\n    return x\ndef use_len():\n    return len([1, 2, 3])\n", ns1)
exec("def read_x():\n    return x\ndef use_len():\n    return len([1, 2, 3])\n", ns2)
f_mod = read_x
f_ns1 = ns1["read_x"]
f_ns2 = ns2["read_x"]

def dispatch(fn, n):
    out = []
    for _ in range(n):
        out.append(fn())
    return out

for _ in range(3):
    print(dispatch(f_mod, 2), dispatch(f_ns1, 2), dispatch(f_ns2, 2))
print(ns1["use_len"](), ns2["use_len"]())

def poly(fns):
    return [f() for f in fns]
fns = [f_mod, f_ns1, f_ns2, f_mod, f_ns1, ns1["use_len"], ns2["use_len"]]
for _ in range(3):
    print(poly(fns))

clone = types.FunctionType(read_x.__code__, ns1)
print(dispatch(clone, 2), clone is read_x)
clone2 = types.FunctionType(read_x.__code__, ns2)
print(dispatch(clone2, 2))
ns1["x"] = "changed"
print(dispatch(clone, 2), dispatch(f_ns1, 2))
read_x.__globals__["x"] = "mod2"
print(dispatch(f_mod, 2), call_read())
del x
try:
    call_read()
except NameError as ex:
    print("NameError", ex)
x = "back"
print(call_read())

def with_defaults(a, b=5):
    return a + b
def callers():
    return with_defaults(1), with_defaults(1, 2), with_defaults(a=1), with_defaults(1, b=7)
for _ in range(3):
    print(callers())

def swap_globals_fn():
    global gf
    def gf(): return "one"
    out = [gf()]
    def other(): return "two"
    globals()["gf"] = other
    out.append(gf())
    return out
print(swap_globals_fn())

def replace_builtin():
    import builtins
    orig = builtins.len
    out = [len([1])]
    builtins.len = lambda o: 99
    out.append(len([1]))
    builtins.len = orig
    out.append(len([1]))
    return out
print(replace_builtin())
print(replace_builtin())

class C:
    def m(self): return "m1"
c = C()
def callm(o): return o.m()
print([callm(c) for _ in range(3)])
C.m = lambda self: "m2"
print([callm(c) for _ in range(3)])
c.m = lambda: "inst"
print([callm(c) for _ in range(3)])

def decorated_swap():
    def f(): return 1
    g = f
    out = []
    for i in range(5):
        out.append(g())
        if i == 2:
            g = lambda: 10
    return out
print(decorated_swap())

def fn_attrs():
    def f(): return f.count
    f.count = 1
    out = [f()]
    f.count = 2
    out.append(f())
    return out
print(fn_attrs())

class Callable_:
    def __call__(self): return "obj"
def poly2(h):
    return [h() for _ in range(2)]
print(poly2(Callable_()), poly2(len.__call__ if False else (lambda: "lam")), poly2(dict), poly2(read_x))
