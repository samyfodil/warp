def mix5(n):
    t = 0
    for i in range(n):
        t += i * 7 % 9
    return t


print(mix5(81))
from enum import Enum, IntEnum, StrEnum, Flag, IntFlag, auto, unique


class C(Enum):
    R = 1
    G = 2
    A = 1

    def describe(self):
        return f"{self.name}={self.value}"

    @classmethod
    def first(cls):
        return list(cls)[0]


print(repr(C.R), str(C.R), C(1), C["G"], list(C), len(C), C.A is C.R, type(C).__name__, repr(C), f"{C.R}", C.R.name, C.R.value)
print(C.__members__, C.R.describe(), C.first(), C.R in C, isinstance(C.G, C), hash(C.R) == hash("R"), C.R == C.R, C.R != C.G)
try:
    C(5)
except ValueError as e:
    print("ValueError:", e)
try:
    class D(C):
        pass
except TypeError as e:
    print("TypeError:", e)
try:
    @unique
    class U(Enum):
        A = 1
        B = 1
except ValueError as e:
    print("ValueError:", e)
try:
    C.R = 3
except AttributeError as e:
    print("AttributeError:", e)


class N(IntEnum):
    ONE = 1
    TWO = auto()


print(repr(N.ONE), str(N.ONE), N.ONE + 1, N.TWO, f"{N.TWO}", N(2), N.ONE == 1, sorted([N.TWO, N.ONE]), isinstance(N.ONE, int))


class S(StrEnum):
    X = auto()
    Y = "why"


print(repr(S.X), str(S.X), S.Y.upper(), S("why"), S.X == "x")


class P(Flag):
    R = 4
    W = 2
    X = 1


print(repr(P.R | P.W), str(P.R | P.W), P.R in (P.R | P.W), repr(P(0)), list(P.R | P.X), repr(~P.R), bool(P(0)))


class Perm(IntFlag):
    READ = 1
    WRITE = 2


print(Perm.READ | Perm.WRITE, int(Perm.READ | Perm.WRITE), Perm.READ & 3)


class Color(Enum):
    RED = auto()
    GREEN = auto()
    BLUE = auto()


print([c.value for c in Color], Color(3), Color["RED"].name)
Animal = Enum("Animal", "ANT BEE CAT")
print(list(Animal), Animal.BEE.value)
match C.G:
    case C.R:
        print("red")
    case C.G:
        print("green")
