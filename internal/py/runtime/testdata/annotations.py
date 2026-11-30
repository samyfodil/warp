def triangle(n: int) -> int:
    total: int = 0
    for i in range(n + 1):
        total += i
    return total


print(triangle(100))


class Point:
    x: float
    y: float = 0.0

    def __init__(self, x: float, y: float = 0.0) -> None:
        self.x = x
        self.y = y

    def scaled(self, k: "float") -> "Point":
        return Point(self.x * k, self.y * k)


p: Point = Point(2.0).scaled(3)
print(p.x, p.y, Point.y)


def greet(name: str, *rest: str, loud: bool = False, **extra: int) -> str:
    out: str = "hi " + name
    if loud:
        out = out.upper()
    return out + "".join(rest) + str(sorted(extra))


print(greet("a"), greet("b", "!", loud=True, z=1))
count: int
values: list[int] = [1, 2, 3]
print(values)
