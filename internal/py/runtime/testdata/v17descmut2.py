# Cached shadow hits (an instance attribute over a class descriptor) while the descriptor object is
# replaced, freed and its storage reused, its class changed, or its type given data-descriptor methods.
import gc


class NonData:
    def __get__(self, obj, cls=None):
        return "nondata"


class Data(NonData):
    def __set__(self, obj, val):
        obj.__dict__["via_data_set"] = val


class Other:
    def __get__(self, obj, cls=None):
        return "other"


class Host:
    attr = NonData()


def read(o):
    return o.attr


h = Host()
h.attr = "shadow"
for _ in range(300):
    read(h)
print(read(h))

# the descriptor replaced by fresh objects of several classes, the old ones freed and reused
descs = [NonData, Data, Other, lambda: 5, lambda: "str" * 3, lambda: [1], lambda: object(), lambda: (1, 2)]
for i in range(400):
    mk = descs[i % len(descs)]
    Host.attr = mk()
    if i % 50 == 0:
        gc.collect()
    v = read(h)
    if i % 100 == 7:
        print(i, v)
junk = [object() for _ in range(1000)]
del junk
print(read(h))

# the descriptor's class changed under a cached entry
d = NonData()
Host.attr = d
h2 = Host()
h2.attr = "shadow2"
for _ in range(300):
    read(h2)
print(read(h2))
d.__class__ = Data
print(read(h2), h2.__dict__)
h2.attr = "assigned"
print(read(h2), h2.__dict__)
d.__class__ = NonData
print(read(h2))
NonData.__set__ = lambda self, obj, val: print("set via NonData now", val)
h2.attr = "again"
print(read(h2))
del NonData.__set__
h2.attr = "once more"
print(read(h2))

# a property of a base overridden by an instance attribute of the same name from the subclass init
class Base:
    @property
    def attr(self):
        return "property"

    @attr.setter
    def attr(self, v):
        self.__dict__["_stored"] = v


class Sub(Base):
    def __init__(self):
        self.__dict__["attr"] = "dict shadow"


s = Sub()
for _ in range(300):
    read(s)
print(read(s))
class Sub2(Base):
    pass


s2 = Sub2()
s2.attr = 1
print([read(x) for x in (s, s2, s, s2)], s2.__dict__)

# many instances, half shadowing, half not, one site
objs = []
for i in range(200):
    o = Host()
    Host.attr = NonData()
    if i % 2:
        o.attr = i
    objs.append(o)
print(sum(1 for o in objs if isinstance(read(o), int)), sum(1 for o in objs if read(o) == "nondata"))
Host.attr = Data()
print(sum(1 for o in objs if isinstance(read(o), int)), sum(1 for o in objs if read(o) == "nondata"))
for o in objs[:5]:
    o.attr = "x"
print([k for o in objs[:3] for k in o.__dict__])

# slots: a slot over a descriptor in a base, and deletion of the slot value
class SB:
    attr = NonData()


class SS(SB):
    __slots__ = ("attr",)


ss = SS()
for _ in range(300):
    try:
        read(ss)
    except AttributeError:
        pass
ss.attr = "slot"
print(read(ss))
del ss.attr
try:
    read(ss)
except AttributeError as e:
    print("AttributeError", e)

# method shadowing: an instance attribute holding a callable over a class method
class M:
    def go(self):
        return "class go"


def call_go(o):
    return o.go()


m = M()
for _ in range(300):
    call_go(m)
m.go = lambda: "instance go"
print(call_go(m))
for _ in range(300):
    call_go(m)
del m.go
M.go = lambda self: "replaced go"
print(call_go(m))
M.go = staticmethod(lambda: "static go")
print(call_go(m))
M.go = classmethod(lambda cls: "class method of " + cls.__name__)
print(call_go(m))
import functools
M.go = functools.partial(lambda a: "partial " + str(a), 1)
print(call_go(m))
