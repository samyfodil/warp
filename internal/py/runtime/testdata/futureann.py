from __future__ import annotations


def sq(n):
    t = 0
    for i in range(n):
        t += i * i
    return t


print(sq(20))


class Node:
    value: int
    next: Node | None = None
    children: list[Node] = []
    weights: dict[str, tuple[int, ...]]
    fn: Callable[[int, str], bool]
    nested: Optional["Node"] = None
    lit: Literal[1, -2, "a"]
    expr: a.b.c[d:e]


print(Node.__annotations__)
v: Undefined = 3
w: 1 + 2 * 3
print(__annotations__, v)
