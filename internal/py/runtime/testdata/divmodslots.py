# divmod is PyNumber_Divmod: an instance's __divmod__ or the other operand's __rdivmod__ (the
# reflected one first for a proper subclass), then the builtin numbers', with its own messages.
from decimal import Decimal
from fractions import Fraction


def t(f):
    try:
        print(repr(f()))
    except Exception as e:
        print(type(e).__name__, e)


class I(int):
    pass


class F(float):
    pass


class D:
    def __divmod__(self, o):
        return ("D", o)

    def __rdivmod__(self, o):
        return ("rD", o)


class N:
    def __divmod__(self, o):
        return NotImplemented


class Sub(I):
    def __rdivmod__(self, o):
        return "sub-r"


class OnlyDivmod:
    def __divmod__(self, o):
        return (1, 2)


t(lambda: divmod(I(7), 2))
t(lambda: divmod(7, I(2)))
t(lambda: divmod(F(7.5), 2))
t(lambda: divmod(D(), 1))
t(lambda: divmod(1, D()))
t(lambda: divmod(N(), 1))
t(lambda: divmod(I(7), Sub(2)))
t(lambda: divmod(OnlyDivmod(), 3))
t(lambda: divmod("s", 1))
t(lambda: divmod(1, "s"))
t(lambda: divmod(1 + 2j, 1))
t(lambda: divmod(7, 0))
t(lambda: divmod(7.0, 0))
t(lambda: divmod(7, 0.0))
t(lambda: divmod(True, 2))
t(lambda: divmod(-7, 2))
t(lambda: divmod(2 ** 70, 3))
t(lambda: divmod(-7.5, 2))
t(lambda: divmod(Fraction(7, 2), 1))
t(lambda: divmod(Decimal(7), 2))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
