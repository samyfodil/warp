import importlib
import importlib.machinery
import importlib.util
import sys
import types

def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))
print(importlib.import_module("encodings.utf_8").__name__, importlib.import_module(".latin_1", "encodings").__name__)
print([f.__name__ for f in sys.meta_path])
spec = importlib.util.find_spec("math")
print(spec.name, spec.origin, spec.loader.__name__, importlib.util.find_spec("no_such_module_zz"))
import colorsys
print(colorsys.__spec__.name, colorsys.__spec__.parent == "")
print(importlib.reload(colorsys) is colorsys)
sys.modules["blocked_zz"] = None
try:
    import blocked_zz
except ModuleNotFoundError as e:
    print("MNFE", e, e.name)
try:
    importlib.import_module("does_not_exist_zz")
except ModuleNotFoundError as e:
    print("MNFE", e, e.name)
try:
    importlib.import_module(".x")
except TypeError as e:
    print("TypeError", e)
print(importlib.util.resolve_name(".b", "a"), importlib.machinery.all_suffixes()[:2])
print(type(sys.implementation) is types.SimpleNamespace, types.SimpleNamespace(a=1, b="x"), types.SimpleNamespace(a=1) == types.SimpleNamespace(a=1))
ns = types.SimpleNamespace(x=1)
ns.self = ns
print(repr(ns))
