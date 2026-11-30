def fib(n):
    a = 0
    b = 1
    for i in range(n):
        t = a + b
        a = b
        b = t
    return a


print(fib(30))


class Registry(type):
    classes = []

    def __new__(mcs, name, bases, ns, **kw):
        cls = super().__new__(mcs, name, bases, ns)
        mcs.classes.append(name)
        cls.tag = kw.get("tag", "none")
        return cls

    def __init__(cls, name, bases, ns, **kw):
        super().__init__(name, bases, ns)
        cls.initialized = True

    def describe(cls):
        return f"{cls.__name__}:{cls.tag}"

    @property
    def upper(cls):
        return cls.__name__.upper()


class Base(metaclass=Registry):
    pass


class Child(Base, tag="kid"):
    def hello(self):
        return "hi"


print(Registry.classes, type(Base).__name__, type(Child) is Registry, isinstance(Child, Registry), isinstance(Child, type))
print(Child.tag, Base.tag, Child.initialized, Child.describe(), Child.upper, Child().hello(), type(Child()).__name__)


class Singleton(type):
    _instances = {}

    def __call__(cls, *args, **kwargs):
        if cls not in cls._instances:
            cls._instances[cls] = super().__call__(*args, **kwargs)
        return cls._instances[cls]


class Config(metaclass=Singleton):
    def __init__(self, value):
        self.value = value


a, b = Config(1), Config(2)
print(a is b, a.value, b.value)


class Plugin:
    registry = {}

    def __init_subclass__(cls, name=None, **kw):
        super().__init_subclass__(**kw)
        Plugin.registry[name or cls.__name__] = cls


class Alpha(Plugin, name="a"):
    pass


class Beta(Plugin):
    pass


print(sorted(Plugin.registry), Plugin.registry["a"] is Alpha)


class Field:
    def __set_name__(self, owner, name):
        self.owner, self.name = owner.__name__, name

    def __get__(self, obj, objtype=None):
        return f"<{self.owner}.{self.name}>"


class Model:
    title = Field()
    body = Field()


print(Model().title, Model.body)


class Meta(type):
    def __repr__(cls):
        return f"<Meta {cls.__name__}>"

    def __len__(cls):
        return len(cls.members)

    def __iter__(cls):
        return iter(cls.members)

    def __getitem__(cls, key):
        return cls.members[key] * 10

    def __contains__(cls, x):
        return x in cls.members


class Colors(metaclass=Meta):
    members = [1, 2, 3]


print(repr(Colors), len(Colors), list(Colors), Colors[1], 2 in Colors, 9 in Colors, [c for c in Colors])
bases = (Base,)
extra = {"tag": "dyn"}


class Dynamic(*bases, **extra):
    pass


print(Dynamic.tag, Dynamic.__mro__[1].__name__, Registry.classes[-1])


def func_meta(name, bases, ns):
    return f"made {name} with {sorted(k for k in ns if not k.startswith('__'))}"


class NotAClass(metaclass=func_meta):
    x = 1


print(NotAClass)
try:
    class Bad(foo=1):
        pass
except TypeError as err:
    print("TypeError:", err)


class M1(type):
    pass


class M2(type):
    pass


class A1(metaclass=M1):
    pass


class A2(metaclass=M2):
    pass


try:
    class Both(A1, A2):
        pass
except TypeError as err:
    print("TypeError:", err)
Point = Registry("Point", (), {"x": 1})
print(Point.x, Point.tag, type(Point).__name__, Registry.classes[-1])


class Counter(type):
    count = 0

    def __call__(cls, *a):
        Counter.count += 1
        return super().__call__(*a)


class Thing(metaclass=Counter):
    def __init__(self, n):
        self.n = n


print([Thing(i).n for i in range(3)], Counter.count)
