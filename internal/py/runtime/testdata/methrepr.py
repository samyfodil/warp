import types


class C:
    def foo(self):
        pass


r = repr(C().foo)
print(r[:r.index(" of ")])
print(repr(classmethod(1).__get__(1)))


def f():
    pass


f.__qualname__ = "renamed"
print(repr(types.MethodType(f, 1)))


class Named:
    __name__ = "named"

    def __call__(self):
        pass


print(repr(types.MethodType(Named(), 2)))


class NotStr:
    def __getattr__(self, name):
        if name == "__qualname__":
            return 3
        raise AttributeError(name)

    def __call__(self):
        pass


print(repr(types.MethodType(NotStr(), 3)))


class Raises:
    def __getattr__(self, name):
        raise KeyError(name)

    def __call__(self):
        pass


try:
    repr(types.MethodType(Raises(), 4))
except KeyError as e:
    print("KeyError", e)
