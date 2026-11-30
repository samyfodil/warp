"""Module doc."""


def tri(n):
    t = 0
    for i in range(n):
        t += i
    return t


print(tri(25))
x: int = 5
y: "List[int]"
z: dict[str, int] = {}
print(__annotations__, x, "y" in dir())


class Point:
    """A point."""
    x: int
    y: float = 0.5
    label: "str" = "p"
    tags: list[str]

    def method(self):
        local: int = 3
        other: str
        return local


print(Point.__annotations__, Point.y, Point.label, hasattr(Point, "x"), Point().method())
print(list(vars(Point))[:4])


class Empty:
    pass


print("__annotations__" in vars(Empty))


def f():
    a: int = 1
    return a


print(f())


class Obj:
    def __init__(self):
        self.attr: int = 4


print(Obj().attr)
la = list[int]
print(la, dict[str, list[int]], tuple[int, ...], tuple[()], type[Point], la.__origin__, la.__args__, la == list[int], la([1, 2]))
u = int | None
print(u, int | str | int, Point | None, list[int] | dict[str, int], u.__args__, isinstance(3, u), isinstance(None, u), isinstance("s", u), u == (int | None))
print(type(la).__name__, type(u).__name__, hash(la) == hash(list[int]))


class Box:
    def __class_getitem__(cls, item):
        return f"Box of {item.__name__}"


print(Box[int])
try:
    isinstance([], list[int])
except TypeError as e:
    print("TypeError:", e)
