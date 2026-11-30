def mix4(n):
    t = 0
    for i in range(n):
        t += i * 3 % 8
    return t


print(mix4(64))
from dataclasses import dataclass, field, fields, asdict, astuple, replace, is_dataclass, FrozenInstanceError, InitVar, KW_ONLY
from typing import ClassVar, List


@dataclass
class Point:
    x: int
    y: int = 0
    tags: List[str] = field(default_factory=list)
    count: ClassVar[int] = 0


p = Point(1, 2)
q = Point(1, 2)
print(p, p == q, p != Point(2), p.tags is not q.tags, Point.count, [f.name for f in fields(p)], is_dataclass(p), is_dataclass(3))
print(asdict(p), astuple(p), replace(p, y=5), Point.__match_args__, hash(Point.__hash__) if Point.__hash__ else None)


@dataclass(order=True, frozen=True)
class Version:
    major: int
    minor: int = 0
    patch: int = 0


vs = [Version(1, 2), Version(1, 0, 5), Version(0, 9)]
print(sorted(vs), Version(1) < Version(1, 1), hash(Version(1, 2)) == hash(Version(1, 2)), {Version(1): "x"}[Version(1)])
try:
    Version(1).major = 3
except FrozenInstanceError as e:
    print("FrozenInstanceError:", e, isinstance(e, AttributeError))


@dataclass
class Inventory:
    name: str
    qty: int = 1
    total: float = field(init=False, repr=False)
    secret: InitVar[str] = "x"

    def __post_init__(self, secret):
        self.total = self.qty * 2.5
        self.code = secret.upper()


inv = Inventory("bolt", 4, secret="abc")
print(inv, inv.total, inv.code, [f.name for f in fields(inv)])


@dataclass
class Base:
    a: int
    b: str = "b"


@dataclass
class Child(Base):
    c: float = 1.0
    _: KW_ONLY
    flag: bool = False


ch = Child(1, "x", 2.0, flag=True)
print(ch, Child(5), [f.name for f in fields(Child)])
for args, kw in [((), {}), ((1, 2, 3, 4), {}), ((1,), {"z": 3}), ((1,), {"a": 2})]:
    try:
        Base(*args, **kw)
    except TypeError as e:
        print("TypeError:", e)
try:
    @dataclass
    class Bad:
        x: int = 1
        y: int
except TypeError as e:
    print("TypeError:", e)
try:
    @dataclass
    class Bad2:
        x: list = []
except ValueError as e:
    print("ValueError:", e)


@dataclass
class Node:
    val: int
    children: list = field(default_factory=list)


tree = Node(1, [Node(2), Node(3, [Node(4)])])
print(asdict(tree))
match Point(3, 4):
    case Point(x, y):
        print("matched", x, y)
print(Point.__eq__(p, 3), Point.__hash__)
