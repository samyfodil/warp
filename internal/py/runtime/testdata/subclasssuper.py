class A:
    def f(self):
        return "A.f"
    x = "A.x"
class B(A):
    def f(self):
        return "B.f"
class S(super):
    def g(self):
        return "S.g"
b = B()
s = S(B, b)
print(s.f(), s.x, s.g(), type(s).__name__, isinstance(s, super), s.__thisclass__ is B, s.__self__ is b, s.__self_class__ is B)
print(repr(s).startswith("<super: <class 'B'>, <B object"))
class T(super):
    def __init__(self, *a):
        super().__init__(*a)
        self.made = True
t = T(B, b)
print(t.f(), t.made, t.__class__.__name__)
u = S(B)
print(u.__self__, u.__get__(b).f(), type(u.__get__(b)).__name__)
try:
    s.missing
except AttributeError as e:
    print("AttributeError", e)
class A2: pass
class B2(A2): pass
b2 = B2()
s2 = super(B2, b2)
print(s2.__thisclass__.__name__, s2.__self__ is b2, s2.__self_class__.__name__, super(B2, B2).__self_class__.__name__)
print(super(B2).__self__, super(B2).__self_class__)
print([k for k in ("__dict__", "__weakref__") if k in type("K", (super,), {}).__dict__])

def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
