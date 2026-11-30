def sq(n):
    s = 0
    for i in range(n):
        s += i * i
    return s


print(sq(20))


class Stack(list):
    def push(self, v):
        self.append(v)
        return self

    def peek(self):
        return self[-1]


s = Stack([1, 2])
s.push(3).push(4)
print(s, len(s), s.peek(), s.pop(), s, isinstance(s, list), isinstance(s, Stack), type(s).__name__, 3 in s, s[0], s[1:])
print(s + [9], sorted(Stack([3, 1, 2])), list(reversed(s)), s == [1, 2, 3], bool(Stack()), sum(s))


class AttrDict(dict):
    def __getattr__(self, name):
        return self[name]


class Defaulting(dict):
    def __missing__(self, key):
        return key * 2


class Lower(dict):
    def __setitem__(self, key, value):
        super().__setitem__(key.lower(), value)

    def __getitem__(self, key):
        return super().__getitem__(key.lower())


d = Defaulting(a=1)
print(d["a"], d["zz"], len(d), "zz" in d, dict(d), isinstance(d, dict))
lo = Lower()
lo["KEY"] = 5
print(lo["key"], lo["Key"], list(lo.keys()), lo)


class Tagged(dict):
    def __init__(self, tag, **kw):
        super().__init__(**kw)
        self.tag = tag


t = Tagged("x", a=1, b=2)
print(t, t.tag, sorted(t.items()), t.get("a"), len(t))


class Point(tuple):
    def __new__(cls, x, y):
        return super().__new__(cls, (x, y))

    @property
    def x(self):
        return self[0]

    def __repr__(self):
        return "Point" + super().__repr__()


p = Point(3, 4)
print(p, p.x, p[1], len(p), p == (3, 4), hash(p) == hash((3, 4)), isinstance(p, tuple), {p: 1}[(3, 4)])


class Name(str):
    def shout(self):
        return self.upper() + "!"


n = Name("bob")
print(n, n.shout(), len(n), n + "x", n == "bob", {n: 1}["bob"], n.startswith("b"), f"{n:>5}", str(n), repr(n))


class Money(int):
    def __repr__(self):
        return "$" + str(int(self))


m = Money(5)
print(m + 1, m * 2, repr(m), m > 3, int(m), isinstance(m, int), f"{m:03d}", str(m))


class Bag(set):
    pass


b = Bag([1, 2, 2])
print(sorted(b), len(b), 2 in b, b | {5} == {1, 2, 5}, isinstance(b, set))


class Weird(list):
    def __len__(self):
        return 42


print(len(Weird([1])), list(Weird([1, 2])))


class MyErr(KeyError):
    pass


try:
    raise MyErr("k")
except LookupError as e:
    print(type(e).__name__, e)


class Singleton:
    _inst = None

    def __new__(cls):
        if cls._inst is None:
            cls._inst = super().__new__(cls)
        return cls._inst


print(Singleton() is Singleton())
