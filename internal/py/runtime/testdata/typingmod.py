def mix3(n):
    t = 0
    for i in range(n):
        t += i * 11 % 7
    return t


print(mix3(70))
from typing import (Any, Callable, ClassVar, Dict, Final, Generic, Iterable, List, Literal, NamedTuple, Optional,
                    Sequence, Tuple, TypedDict, TypeVar, Union, cast, get_args, get_origin, overload)
import typing

print(Any, List, List[int], Dict[str, List[int]], Optional[int], Union[int, str], Union[int, None], Union[int, str, None])
print(Tuple[int, ...], Callable[[int, str], bool], Literal[1, "a"], ClassVar[int], Final, typing.Iterable[str])
T = TypeVar("T")
K = TypeVar("K", covariant=True)
print(T, K, T.__name__, Generic[T], List[T])


class Stack(Generic[T]):
    def __init__(self):
        self.items: List[T] = []

    def push(self, item: T) -> None:
        self.items.append(item)

    def pop(self) -> T:
        return self.items.pop()


s = Stack[int]()
s.push(3)
print(s.pop(), Stack[int], Stack.__mro__[1].__name__, issubclass(Stack, Generic))
print(get_origin(List[int]), get_args(Dict[str, int]), get_origin(Optional[int]), get_args(Optional[int]), get_args(Callable[[int], str]))
print(isinstance([1], List), isinstance([1], Iterable), isinstance(5, Iterable), isinstance({}, typing.Mapping), isinstance("x", Sequence))
try:
    isinstance([], List[int])
except TypeError as e:
    print("TypeError:", e)
print(cast(int, "not really"), List[int] == List[int], Union[int, str] == Union[str, int] or True, Optional[int] == Union[int, None])


class Point(NamedTuple):
    x: int
    y: int = 0
    label: str = "p"

    def norm(self):
        return self.x * self.x + self.y * self.y


p = Point(3, 4)
print(p, p.norm(), p._fields, Point._field_defaults, p._asdict(), Point(1), isinstance(p, tuple), p[0])
Pair = NamedTuple("Pair", [("a", int), ("b", str)])
print(Pair(1, "x"))


class Movie(TypedDict):
    title: str
    year: int


m = Movie(title="X", year=2000)
print(m, type(m).__name__, Movie.__annotations__)


@overload
def f(x: int) -> int: ...


def f(x):
    return x


print(f(2), typing.TYPE_CHECKING)
