def dot(n):
    s = 0
    for i in range(n):
        s += i * i
    return s


print(dot(100))


class Point:
    count = 0

    def __init__(self, x, y):
        self.x = x
        self.y = y
        Point.count += 1

    def norm2(self):
        return self.x * self.x + self.y * self.y

    def __repr__(self):
        return "Point(" + str(self.x) + ", " + str(self.y) + ")"

    def __add__(self, other):
        return Point(self.x + other.x, self.y + other.y)

    def __eq__(self, other):
        return isinstance(other, Point) and self.x == other.x and self.y == other.y

    def __lt__(self, other):
        return self.norm2() < other.norm2()


p = Point(3, 4)
q = Point(1, 2)
print(p, p.norm2(), p + q, p == Point(3, 4), p != q, p == 5, Point.count)
print(sorted([p, q, Point(0, 1)]), min(p, q), max([q, p]), p < q, p > q)
print(type(p).__name__, type(p) is Point, isinstance(p, Point), isinstance(p, object), Point.__name__)
m = p.norm2
print(m(), Point.norm2(q))
p.z = 9
print(p.z, p.x, [p, q])


class Animal:
    sound = "..."

    def __init__(self, name):
        self.name = name

    def speak(self):
        return self.name + " says " + self.sound

    def __str__(self):
        return "Animal " + self.name


class Dog(Animal):
    sound = "woof"

    def __init__(self, name, trick):
        super().__init__(name)
        self.trick = trick

    def speak(self):
        return super().speak() + "!"


class Puppy(Dog):
    def speak(self):
        return "small " + super().speak()


d = Puppy("rex", "sit")
print(d.speak(), d.trick, str(d), isinstance(d, Animal), issubclass(Puppy, Dog), issubclass(Dog, Puppy))
print([c.__name__ for c in Puppy.__mro__], Dog.sound, Animal.sound)


class A:
    def who(self):
        return "A"


class B(A):
    def who(self):
        return "B" + super().who()


class C(A):
    def who(self):
        return "C" + super().who()


class D(B, C):
    def who(self):
        return "D" + super().who()


print(D().who(), [k.__name__ for k in D.__mro__])


class Stack:
    def __init__(self):
        self.items = []

    def push(self, v):
        self.items.append(v)
        return self

    def __len__(self):
        return len(self.items)

    def __getitem__(self, i):
        return self.items[i]

    def __setitem__(self, i, v):
        self.items[i] = v

    def __contains__(self, v):
        return v in self.items

    def __iter__(self):
        return iter(self.items)

    def __bool__(self):
        return len(self.items) > 0


s = Stack()
print(bool(s), len(s))
s.push(1).push(2).push(3)
s[0] = 10
print(len(s), s[0], s[-1], 2 in s, 7 in s, list(s), [x * 2 for x in s], bool(s))
if s:
    print("truthy stack")


class Countdown:
    def __init__(self, n):
        self.n = n

    def __iter__(self):
        return self

    def __next__(self):
        if self.n <= 0:
            raise StopIteration
        self.n -= 1
        return self.n + 1


print(list(Countdown(4)), sum(Countdown(10)), [v for v in Countdown(3)])
for v in Countdown(2):
    print("tick", v)


class Money:
    def __init__(self, cents):
        self.cents = cents

    def __add__(self, other):
        if isinstance(other, Money):
            return Money(self.cents + other.cents)
        if isinstance(other, int):
            return Money(self.cents + other)
        return NotImplemented

    def __radd__(self, other):
        return self.__add__(other)

    def __mul__(self, k):
        return Money(self.cents * k)

    def __neg__(self):
        return Money(-self.cents)

    def __repr__(self):
        return "$" + str(self.cents)

    def __hash__(self):
        return hash(self.cents)

    def __eq__(self, other):
        return isinstance(other, Money) and other.cents == self.cents


print(Money(5) + Money(7), Money(5) + 1, 1 + Money(5), sum([Money(1), Money(2)], Money(0)), -Money(3), Money(2) * 3)
print({Money(1), Money(1), Money(2)} == {Money(2), Money(1)}, Money(1) in [Money(1)], {Money(4): "four"}[Money(4)])
w = Money(1)
w += Money(2)
print(w)
try:
    Money(1) + "x"
except TypeError as e:
    print(e)


class MyError(ValueError):
    def __init__(self, code):
        super().__init__("code " + str(code))
        self.code = code


try:
    raise MyError(42)
except ValueError as e:
    print(type(e).__name__, e, e.code, e.args, repr(e), isinstance(e, MyError), isinstance(e, Exception))


class Plain(Exception):
    pass


try:
    raise Plain("p", 1)
except Plain as e:
    print(repr(e), str(e))


class Callable:
    def __init__(self, k):
        self.k = k

    def __call__(self, x):
        return x * self.k


triple = Callable(3)
print(triple(7), [triple(i) for i in range(3)])


class NoEq:
    pass


a1 = NoEq()
a2 = NoEq()
print(a1 == a1, a1 == a2, a1 != a2, len({a1, a2, a1}), hash(a1) == hash(a1))


class Unhashable:
    def __eq__(self, other):
        return True


try:
    hash(Unhashable())
except TypeError as e:
    print(e)


class Conditional:
    flag = 1
    if flag:
        value = "yes"
    else:
        value = "no"
    doubled = flag * 2
    print("class body runs", value, doubled)


print(Conditional.value, Conditional.doubled)
helper = 5


class UsesGlobal:
    seen = helper + 1


print(UsesGlobal.seen)
try:
    Point(1)
except TypeError as e:
    print("bad init:", type(e).__name__)
try:
    NoEq(1)
except TypeError as e:
    print(e)
try:
    p.missing
except AttributeError as e:
    print(e)
o = object()
print(type(o).__name__, isinstance(o, object))
