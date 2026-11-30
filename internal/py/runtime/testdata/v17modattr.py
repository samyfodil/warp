# Attribute loads and method calls on modules (math.floor(x), os.path.join(...)) cached per site,
# against the module's attributes rebound, deleted and added, a module __getattr__, __class__
# assignment to a ModuleType subclass with a property, and the module dict replaced.
import math
import os.path
import sys
import types
import json


def floor(x):
    return math.floor(x)


def join(a, b):
    return os.path.join(a, b)


def dumps(o):
    return json.dumps(o)


for _ in range(300):
    floor(1.5)
    join("a", "b")
    dumps([1])
print(floor(2.7), join("a", "b"), dumps({"k": 1}))

# rebound
orig = math.floor
math.floor = lambda x: "patched floor"
print(floor(2.7))
math.floor = orig
print(floor(2.7))
del math.floor
try:
    floor(2.7)
except AttributeError as e:
    print("AttributeError", e)
math.floor = orig
print(floor(-2.7))
os.path.join = lambda a, b: a + "|" + b
print(join("a", "b"))
os.path.join = __import__("posixpath").join
print(join("a", "b"))

# a module whose attributes are made and removed
mod = types.ModuleType("m17")
mod.f = lambda x: "f1 " + str(x)
sys.modules["m17"] = mod
import m17


def callf(x):
    return m17.f(x)


for _ in range(300):
    callf(1)
print(callf(2))
m17.f = lambda x: "f2 " + str(x)
print(callf(2))
del m17.f
try:
    callf(2)
except AttributeError as e:
    print("AttributeError", e)
m17.__dict__["f"] = lambda x: "f3 " + str(x)
print(callf(3))
m17.__dict__.update(f=lambda x: "f4 " + str(x))
print(callf(4))


def getattr_hook(name):
    return lambda x: "module getattr " + name


del m17.__dict__["f"]
m17.__getattr__ = getattr_hook
print(callf(5))
m17.f = lambda x: "set again " + str(x)
print(callf(6))
del m17.f
print(callf(7))
del m17.__getattr__
try:
    callf(8)
except AttributeError as e:
    print("AttributeError", e)


# __class__ assignment to a module subclass with a data descriptor over a cached name
class Fancy(types.ModuleType):
    @property
    def f(self):
        return lambda x: "property f " + str(x)


m17.f = lambda x: "plain f " + str(x)
for _ in range(300):
    callf(1)
m17.__class__ = Fancy
print(callf(9))
m17.__class__ = types.ModuleType
print(callf(9))


# the module replaced in sys.modules while a function holds the old one
import m17 as old
fresh = types.ModuleType("m17")
fresh.f = lambda x: "fresh " + str(x)
sys.modules["m17"] = fresh


def callf2(x):
    return old.f(x)


print(callf2(1))
import m17 as newer
print(newer is fresh, newer.f(1))


# the module global of a function in another module: a function's __globals__ is that module's dict
src = "def g():\n    return val\n"
mg = types.ModuleType("m18")
exec(src, mg.__dict__)
sys.modules["m18"] = mg
mg.val = 1
for _ in range(300):
    mg.g()
print(mg.g())
mg.val = 2
print(mg.g())
mg.__dict__["val"] = 3
print(mg.g())
del mg.val
try:
    mg.g()
except NameError as e:
    print("NameError", e)

# submodule attributes appearing after import
import collections
for _ in range(300):
    collections.abc if hasattr(collections, "abc") else None
import collections.abc
print(collections.abc.Mapping.__name__)
print(sys.modules["collections"].__dict__.get("abc") is collections.abc)

# constants and classes read through a module
def pi():
    return math.pi


for _ in range(300):
    pi()
math.pi = 3
print(pi())
math.pi = __import__("math").tau / 2
print(round(pi(), 5))
