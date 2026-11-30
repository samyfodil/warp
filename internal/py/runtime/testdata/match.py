def tri(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(tri(40))


def kind(x):
    match x:
        case 0 | 1:
            return "bit"
        case True:
            return "true"
        case None:
            return "none"
        case int(n) if n < 0:
            return f"neg {n}"
        case int() | float():
            return "number"
        case "go" | "stop" as cmd:
            return "cmd " + cmd
        case str(s):
            return "str " + s
        case []:
            return "empty"
        case [x]:
            return f"one {x}"
        case [x, y]:
            return f"pair {x} {y}"
        case [first, *rest]:
            return f"head {first} rest {rest}"
        case {"op": op, "args": [a, b]}:
            return f"call {op}({a}, {b})"
        case {"name": name, **others}:
            return f"named {name} {sorted(others.items())}"
        case {}:
            return "dict"
        case _:
            return "other"


for v in [0, 1, True, None, -3, 7, 2.5, "go", "stop", "hey", [], [9], (1, 2), [1, 2, 3, 4],
          range(3), {"op": "+", "args": [1, 2]}, {"name": "x", "b": 2, "a": 1}, {"k": 1}, {1, 2}]:
    print(repr(v), "->", kind(v))


class Point:
    __match_args__ = ("x", "y")

    def __init__(self, x, y):
        self.x = x
        self.y = y


class Point3(Point):
    __match_args__ = ("x", "y", "z")

    def __init__(self, x, y, z):
        super().__init__(x, y)
        self.z = z


def where(p):
    match p:
        case Point3(0, 0, 0):
            return "origin3"
        case Point(0, 0):
            return "origin"
        case Point(x=0, y=y):
            return f"on y at {y}"
        case Point(x, 0):
            return f"on x at {x}"
        case Point3(_, _, z) if z > 5:
            return f"high {z}"
        case Point(x, y):
            return f"at {x},{y}"
        case _:
            return "not a point"


for p in [Point(0, 0), Point3(0, 0, 0), Point(0, 4), Point(3, 0), Point3(1, 2, 9), Point3(1, 2, 3), Point(5, 6), 3]:
    print(where(p))


def first_last(seq):
    match seq:
        case [a, *_, b]:
            return a, b
        case [a]:
            return a, a
    return None


print(first_last([1, 2, 3, 4]), first_last((5,)), first_last([]), first_last("abc"))


def nested(v):
    match v:
        case [("a" | "b") as tag, [*inner]] if inner:
            return tag, inner
        case [tag, {"x": int() as x}]:
            return tag, x
        case _:
            return "no"


print(nested(["a", [1, 2]]), nested(["b", []]), nested(["c", {"x": 4}]), nested(["c", {"x": "s"}]))


class Color:
    RED = 1
    GREEN = 2


def color(c):
    match c:
        case Color.RED:
            return "red"
        case Color.GREEN:
            return "green"
        case -1:
            return "minus"
        case 1.5 | 2.5:
            return "odd"
    return "unknown"


print(color(1), color(2), color(-1), color(1.5), color(9))

match 5:
    case x:
        pass
print("bound", x)

match [1, 2, 3]:
    case [1, *mid, 3]:
        print("mid", mid)

match {"a": 1}:
    case {"b": _}:
        print("no")
    case {"a": 1, **rest}:
        print("rest", rest)


class NoArgs:
    pass


try:
    match NoArgs():
        case NoArgs(1):
            pass
except TypeError as e:
    print("TypeError", e)

try:
    match 1:
        case len():
            pass
except TypeError as e:
    print("TypeError", e)

try:
    match Point(1, 2):
        case Point(1, 2, 3):
            pass
except TypeError as e:
    print("TypeError", e)

try:
    match 1:
        case int(1, 2):
            pass
except TypeError as e:
    print("TypeError", e)


class Missing:
    __match_args__ = ("nope",)


match Missing():
    case Missing(v):
        print("got", v)
    case _:
        print("missing attr fails the match")


class MyList(list):
    pass


match MyList([1, 2]):
    case [a, b]:
        print("sub list", a, b)

match "x":
    case str() as s if s == "x":
        print("guard ok")
