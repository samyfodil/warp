# What a metaclass defines comes before type's own getsets and members when a class's attribute is
# read (type_getattro): a property and a plain value of the metaclass's shadow __bases__, __name__,
# __mro__ and __flags__, which type's getsets still answer when read through them.

class Desc:
    def __get__(self, obj, cls):
        return ("desc", cls.__name__)

    def __set__(self, obj, value):
        raise AttributeError("read-only")


class Meta(type):
    @property
    def __bases__(cls):
        return (int,)

    @property
    def __name__(cls):
        return "renamed"

    __flags__ = 7
    __mro__ = Desc()


class C(metaclass=Meta):
    pass


class D(C):
    x = 1


print(C.__bases__, C.__name__, C.__flags__, C.__mro__)
print(D.__bases__, D.__name__, D.__flags__)
print(type.__dict__["__bases__"].__get__(C), type.__dict__["__name__"].__get__(D))
print(type.__dict__["__mro__"].__get__(D) == (D, C, object))
print(issubclass(C, int), issubclass(D, C), isinstance(D(), C))
print(C.__module__ == __name__, D.__module__ == __name__, D.x)
print("__dict__" in Meta.__dict__, type(C.__dict__).__name__)
print(C.__qualname__, C.__doc__)


class Plain(type):
    pass


class E(metaclass=Plain):
    pass


print(E.__bases__, E.__name__, E.__mro__ == (E, object), E.__module__ == __name__)
