# An AttributeError subclass is an AttributeError wherever CPython catches one: getattr's default,
# hasattr, a class's __getattr__ fallback.
class MyAttrError(AttributeError):
    pass

class A:
    def __getattr__(self, name):
        raise MyAttrError(name)

a = A()
print(getattr(a, "x", "dflt"))
print(hasattr(a, "x"))

class B:
    def __getattribute__(self, name):
        raise MyAttrError(name)
    def __getattr__(self, name):
        return "fallback " + name

print(B().y)

class Other(Exception):
    pass

class D:
    def __getattr__(self, name):
        raise Other(name)

try:
    getattr(D(), "z", None)
except Other as e:
    print("Other", e)

# RawIOBase.read: what readinto says it read, as long as the buffer holds it.
import io

class Grow(io.RawIOBase):
    def readinto(self, b):
        b[:3] = b"abc"
        return 3

class Short(io.RawIOBase):
    def readinto(self, b):
        b[:2] = b"xy"
        return 2

class Neg(io.RawIOBase):
    def readinto(self, b):
        return -2

class Huge(io.RawIOBase):
    def readinto(self, b):
        return 1 << 70

g = Grow()
print(g.closed, g.read(2), g.read(5), g.read(0))
g.close()
print(g.closed)
print(Short().read(4))
for cls in (Neg, Huge):
    try:
        cls().read(4)
    except Exception as e:
        print(type(e).__name__, e)

class C(io.RawIOBase):
    @property
    def closed(self):
        raise MyAttrError("closed")

try:
    C().read(1)
except NotImplementedError:
    print("NotImplementedError")
