# Class instantiation sites, against __new__/__init__ replaced after warm-up, metaclass __call__,
# the class name rebound, and constructors that raise, return other objects or re-enter.
import threading


class P:
    def __init__(self, x):
        self.x = x


def make(x):
    return P(x)


def warm(f, a, n=300):
    v = None
    for _ in range(n):
        v = f(a)
    return v


print(warm(make, 1).x)
P.__init__ = lambda self, x: setattr(self, "x", x * 10)
print(make(2).x)


def newinit(self, x):
    self.x = -x


P.__init__ = newinit
print(make(3).x)


class N:
    def __init__(self, x):
        self.x = x


def make_n(x):
    return N(x)


print(warm(make_n, 1).x)
N.__new__ = lambda cls, x: "from __new__ %s" % x
print(make_n(4))
N.__new__ = lambda cls, x: object.__new__(cls)
print(make_n(5).x)


class Other:
    def __init__(self, x):
        self.y = x


Pold = P
P = Other
print(make(6).y)
P = Pold
print(make(7).x)


class Meta(type):
    def __call__(cls, *a):
        return ("meta", a)


class Q(metaclass=Meta):
    def __init__(self, x):
        raise AssertionError


def make_q(x):
    return Q(x)


print(make_q(1))


class R:
    def __new__(cls, x):
        return x if x else object.__new__(cls)

    def __init__(self, x):
        print("R init", x)


def make_r(x):
    return R(x)


print(warm(make_r, 5) if False else 0)
for v in (0, 5, R, 0):
    r = make_r(v)
    print(type(r).__name__)


class Raises:
    def __init__(self, x):
        if x:
            raise ValueError(x)


def make_raises(x):
    return Raises(x)


for _ in range(300):
    make_raises(0)
for v in (1, 0, "two"):
    try:
        print(type(make_raises(v)).__name__)
    except ValueError as e:
        print("ValueError", e)


class Slots:
    __slots__ = ("a",)

    def __init__(self, a):
        self.a = a


def make_slots(a):
    return Slots(a)


print(warm(make_slots, 3).a)
try:
    make_slots()
except TypeError as e:
    print("TypeError", e)
try:
    make_slots(1, 2)
except TypeError as e:
    print("TypeError", e)

# __init__ returning non-None, init that calls the class again (recursion), subclass with super
class Ret:
    def __init__(self):
        return 5


def make_ret(_):
    return Ret()


try:
    warm(make_ret, 0, 3)
except TypeError as e:
    print("TypeError", e)


class Rec:
    def __init__(self, n):
        self.child = Rec(n - 1) if n else None
        self.n = n


def depth(r):
    d = 0
    while r is not None:
        d, r = d + 1, r.child
    return d


def make_rec(n):
    return Rec(n)


print(depth(make_rec(50)), depth(warm(make_rec, 20)))


class Base:
    def __init__(self, v):
        self.v = v


class Der(Base):
    def __init__(self, v):
        super().__init__(v + 1)


def make_der(v):
    return Der(v)


print(warm(make_der, 1).v)
Base.__init__ = lambda self, v: setattr(self, "v", "patched")
print(make_der(1).v)
del Der.__init__
print(make_der(1).v)

# a dataclass, a namedtuple, an Enum, an exception class, a builtin type subclass through one site
import dataclasses, collections, enum


@dataclasses.dataclass
class DC:
    a: int
    b: int = 2


NT = collections.namedtuple("NT", "a b")


class E(enum.Enum):
    X = 1
    Y = 2


class MyList(list):
    def __init__(self, *a):
        super().__init__(a)


class MyErr(Exception):
    pass


def call(c, *a):
    return c(*a)


for _ in range(300):
    call(DC, 1)
    call(NT, 1, 2)
    call(E, 1)
    call(MyList, 1, 2)
    call(MyErr, "e")
    call(int, "5")
    call(str, 5)
    call(dict, a=1) if False else call(dict)
    call(list, (1, 2))
    call(tuple, [1])
    call(set, [1, 1])
    call(object)
print(call(DC, 1), call(NT, 1, 2), call(E, 2), call(MyList, 1, 2), repr(call(MyErr, "e")), call(int, "5"), call(str, 5))
for bad in ((DC,), (E, 3), (int, "x"), (object, 1)):
    try:
        call(*bad)
    except (TypeError, ValueError) as e:
        print(type(e).__name__, e)

# instances created concurrently while another thread rebinds __init__
results = []
stop = []


def worker(i):
    for _ in range(2000):
        P(i)
    results.append(i)


P = Pold
P.__init__ = newinit
ts = [threading.Thread(target=worker, args=(i,)) for i in range(4)]
for t in ts:
    t.start()
for _ in range(50):
    P.__init__ = lambda self, x: setattr(self, "x", x)
    P.__init__ = newinit
for t in ts:
    t.join()
print(sorted(results))
