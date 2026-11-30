def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))
class F:
    def a(self): pass
m = F().a
for obj in (m, len, print.__call__, (1).__add__, lambda: 0, iter([]), 3, "s", None):
    try:
        obj.__class__ = F
    except Exception as e:
        print(type(obj).__name__, type(e).__name__, e)
class M(type): pass
class M2(type): pass
class C(metaclass=M): pass
C.__class__ = M2
print(type(C).__name__)
class D: pass
try:
    D.__class__ = M
except TypeError as e:
    print(e)
try:
    int.__class__ = M
except TypeError as e:
    print(e)
try:
    C.__class__ = 3
except TypeError as e:
    print(e)
class N: pass
try:
    C.__class__ = N
except TypeError as e:
    print(e)
def outer():
    def inner():
        global ig
        def ig(): pass
        class IC: pass
        global IC2
        class IC2: pass
        return IC
    return inner()
print(outer().__qualname__, ig.__qualname__, IC2.__qualname__)
class F:
    def a(self): pass
class G: pass
for obj in (F().a, len, lambda: 0, 3, G(), G, int, __import__("sys")):
    try:
        del obj.__class__
    except Exception as e:
        print(type(e).__name__, e)
for obj in (int, str):
    try:
        del obj.foo
    except Exception as e:
        print(type(e).__name__, e)
def gen[T](): pass
def ng(): pass
print(gen.__type_params__, ng.__type_params__)
for v in (None, 42, ["x"]):
    try:
        ng.__type_params__ = v
    except TypeError as e:
        print(e)
try:
    del ng.__type_params__
except TypeError as e:
    print(e)
ng.__type_params__ = gen.__type_params__
print(ng.__type_params__, "__type_params__" in ng.__dict__)
