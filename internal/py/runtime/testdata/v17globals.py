# Global and builtin lookups cached per site, against module globals changing: deleted, rebound, the
# module dict replaced through exec, names appearing in builtins later, functions whose __globals__
# differ, class bodies and comprehensions, nonlocal cells.
import builtins
import types

counter = 0


def bump():
    global counter
    counter += 1
    return counter


def read_counter():
    return counter


for _ in range(300):
    bump()
    read_counter()
print(read_counter())
counter = "str now"
print(read_counter())
del counter
try:
    read_counter()
except NameError as e:
    print("NameError", e)
counter = 5
print(read_counter())

realpow = pow


# a name that is first a builtin, then a global, then a builtin again
def read_pow(x):
    return pow(x, 2)


print([read_pow(3) for _ in range(300)][-1])
pow = lambda x, y: "global pow"
print(read_pow(3))
del pow
print(read_pow(3))
builtins.pow = lambda x, y: "builtins pow"
print(read_pow(3))
del builtins.pow
try:
    read_pow(3)
except NameError as e:
    print("NameError", e)
import math
builtins.pow = math.pow
print(read_pow(3))
builtins.pow = realpow
print(read_pow(3))


# a new name added to builtins after sites missed it
def read_new():
    return newbuiltin


for _ in range(5):
    try:
        read_new()
    except NameError:
        pass
builtins.newbuiltin = "from builtins"
print(read_new())
newbuiltin = "from globals"
print(read_new())
del newbuiltin
print(read_new())
del builtins.newbuiltin


# one function body run against different globals
src = "def f():\n    return v\n"
g1, g2 = {"v": 1}, {"v": 2}
exec(src, g1)
exec(src, g2)
for _ in range(300):
    g1["f"]()
    g2["f"]()
print(g1["f"](), g2["f"]())
g1["v"] = "changed"
del g2["v"]
print(g1["f"]())
try:
    g2["f"]()
except NameError as e:
    print("NameError", e)
f2 = types.FunctionType(g1["f"].__code__, {"v": "third"})
print(f2(), g1["f"]())
f2.__globals__["v"] = "third changed"
print(f2())


# globals() writes, a global defined by a decorator, global in nested scopes
def setter():
    globals()["via_globals"] = 1


def getter():
    return via_globals


for _ in range(3):
    try:
        getter()
    except NameError:
        pass
setter()
print(getter())
globals().pop("via_globals")
try:
    getter()
except NameError:
    print("gone")


def make_counter():
    n = 0

    def inc():
        nonlocal n
        n += 1
        return n

    return inc


c1, c2 = make_counter(), make_counter()
for _ in range(300):
    c1()
print(c1(), c2(), c1())


# class bodies and comprehensions see globals and builtins
class K:
    ln = len("abc")
    items = [len(x) for x in ("a", "bb")]
    again = [counter for _ in range(2)]


print(K.ln, K.items, K.again)
counter = 6
print(K.again, [counter for _ in range(2)])


# a global rebound from another thread-less callback while a loop runs
def loop_with_rebind():
    global rebound
    total = 0
    for i in range(100):
        total += rebound
        if i == 50:
            rebound = 100
    return total


rebound = 1
print(loop_with_rebind())
rebound = 1
print(loop_with_rebind())


# a global that holds a builtin function, a bound method, a class
glen = len
gm = [].append
gc_ = int


def use_globals(x):
    return glen(x), gc_(x)


print(use_globals("12"))
glen = str.upper
gc_ = float
try:
    print(use_globals("12"))
except TypeError as e:
    print("TypeError", e)

# __builtins__ replaced in a function's globals
def uses_builtin():
    return len("abc")


for _ in range(300):
    uses_builtin()
fb = types.FunctionType(uses_builtin.__code__, {"__builtins__": {"len": lambda x: "custom len"}})
print(fb(), uses_builtin())
fb2 = types.FunctionType(uses_builtin.__code__, {})
print(fb2())
fb3 = types.FunctionType(uses_builtin.__code__, {"__builtins__": {}})
try:
    fb3()
except NameError as e:
    print("NameError", e)

# __getattr__ at module level does not apply to global loads; module __dict__ identity
import sys
mod = sys.modules[__name__]
mod.viamod = "set through module"
print(viamod)
del mod.viamod
try:
    viamod
except NameError:
    print("viamod gone")
