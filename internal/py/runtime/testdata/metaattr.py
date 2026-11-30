# A metaclass's data descriptor comes before the class's own attribute (type_getattro); a non-data
# one after it.


class Meta(type):
    @property
    def k(cls):
        return "meta prop " + cls.__name__

    def m(cls):
        return "meta method"

    @property
    def ro(cls):
        return "meta ro"


class C(metaclass=Meta):
    k = 1
    m = 2


print(C.k, C.m, C.ro)


class Set:
    def __get__(self, obj, owner):
        return "set desc get"

    def __set__(self, obj, v):
        pass


class NoSet:
    def __get__(self, obj, owner):
        return "noset desc get"


class Meta2(type):
    d = Set()
    n = NoSet()


class D(metaclass=Meta2):
    d = "own d"
    n = "own n"


print(D.d, D.n)
for i in range(3):
    print(C.k, D.d, D.n)
Meta2.n = Set()
print(D.n)
del Meta.k
print(C.k)
try:
    C.ro = 5
except AttributeError as e:
    print("AttributeError", e)
print(C.ro, "ro" in C.__dict__)
D.d = "stored"
print(D.d, D.__dict__["d"])
