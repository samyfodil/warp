# Behaviors the Django benchmark app (scripts/djangobench) depends on.

# dict.clear() on an instance's __dict__ clears the instance's attributes; the view stays live
# (django.conf.LazySettings.__setattr__ clears it, then LazyObject writes _wrapped through it).
class A:
    w = None


a = A()
a.__dict__.clear()
a.__dict__["w"] = 1
print("clear then write:", a.w, a.__dict__)
b = A()
b.w = 4
b.x = [1]
d = b.__dict__
d.clear()
print("cleared:", b.w, b.__dict__, hasattr(b, "x"), d is b.__dict__)
d["w"] = 5
print("written through the old view:", b.w, b.__dict__)
b.y = 6
print("set after clear:", d)


class B:
    pass


e = B()
e.__dict__.clear()
e.__dict__["z"] = 6
print("plain:", e.z, getattr(e, "z", "missing"), len(e.__dict__))


class Fin:
    def __del__(self):
        print("finalized")


f = B()
f.fin = Fin()
f.__dict__.clear()
print("after clear of a finalizable value")

# type.__call__ runs type(obj).__init__ when __new__ returns an instance of a subclass
# (asgiref.local.Local.__new__ returns a _DefaultLocal or a _ThreadCriticalLocal).
_osa = object.__setattr__


class L:
    def __new__(cls, crit=False):
        if cls is not L:
            raise TypeError("no subclassing")
        return object.__new__(D)

    def __init__(self, crit=False):
        print("L.__init__", crit)

    def __getattr__(self, k):
        return ("L.__getattr__", k)


class D(L):
    def __init__(self, crit=False):
        super().__init__(crit)
        print("D.__init__", crit)
        _osa(self, "_lock", "lock")

    def __getattr__(self, k):
        return ("D.__getattr__", k)


x = L()
print(type(x).__name__, x._lock, x.other)
y = L(crit=True)
print(y.__dict__)


class Other:
    def __init__(self):
        print("Other.__init__ must not run")


class M:
    def __new__(cls):
        return object.__new__(Other)

    def __init__(self):
        print("M.__init__ must not run")


print(type(M()).__name__)
