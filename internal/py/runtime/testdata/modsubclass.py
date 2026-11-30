def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))
import sys
import types


class M(types.ModuleType):
    flag = "class attr"

    @property
    def prop(self):
        return "prop of " + self.__name__

    def method(self):
        return "method on " + self.__name__

    def __getattr__(self, name):
        return "missing " + name


m = M("mymod", "doc")
m.x = 1
print(type(m).__name__, isinstance(m, types.ModuleType), m.__name__, m.__doc__, m.x, m.flag, m.prop, m.method(), m.nothere)
print(repr(m).startswith("<module 'mymod'"), sorted(k for k in m.__dict__ if not k.startswith("__")))
sys.modules["mymod"] = m
import mymod
print(mymod is m)


class Lazy(types.ModuleType):
    def __repr__(self):
        return "<lazy>"


me = sys.modules[__name__]
plain = types.ModuleType("plain")
plain.__class__ = Lazy
print(repr(plain), type(plain).__name__)
plain.__class__ = types.ModuleType
print(type(plain).__name__)
try:
    plain.__class__ = int
except TypeError as e:
    print("TypeError", e)
pg = types.ModuleType("pg")
pg.__getattr__ = lambda name: "pep562 " + name
print(pg.anything)

e = ImportError('m', name='n', path='p'); print(e.msg, e.name, e.path, str(e), e.args, repr(e))
e2 = ImportError(); print(repr(e2.msg), str(e2))
e3 = ImportError('a','b'); print(repr(e3.msg), str(e3))
print(hasattr(e, 'name_from'))
try: ImportError(foo=1)
except TypeError as x: print(x)
class E(ImportError):
    def __init__(self, *a, **k): super().__init__(*a, **k)
print(E('x', name='y').name, ModuleNotFoundError("q", name="z").name)
e.msg = 'changed'; print(str(e))
try: import nosuchmod_zz
except ImportError as x: print(x.name, repr(x.path), x.msg)
try: from colorsys import nosuchname_zz
except ImportError as x: print(x.name, str(x).split(' (')[0])
