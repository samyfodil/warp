import operator


def mix(n):
    t = 0
    for i in range(n):
        t += i * 19 % 11
    return t


print(mix(70))


class M:
    def __init__(self, v):
        self.v = v

    def __matmul__(self, o):
        return M(self.v * (o.v if isinstance(o, M) else o))

    def __rmatmul__(self, o):
        return M(o * self.v + 1000)

    def __repr__(self):
        return f"M({self.v})"


a, b = M(3), M(4)
print(a @ b, 2 @ a, a @ 5)
c = a
c @= b
print(c, a, c is a)


class I(M):
    def __imatmul__(self, o):
        self.v += 1
        return self

    def __itruediv__(self, o):
        self.v /= o
        return self

    def __ifloordiv__(self, o):
        self.v //= o
        return self

    def __imod__(self, o):
        self.v %= o
        return self

    def __ipow__(self, o):
        self.v **= o
        return self

    def __ilshift__(self, o):
        self.v <<= o
        return self

    def __irshift__(self, o):
        self.v >>= o
        return self


x = I(10)
y = x
x @= 0
x //= 3
x **= 2
x <<= 3
x >>= 1
x %= 7
print(x, x is y)
x /= 2
print(x, x is y)

for expr in ["1 @ 2", "[1] @ [2]"]:
    try:
        eval(expr) if False else (1 @ 2 if expr == "1 @ 2" else [1] @ [2])
    except TypeError as e:
        print(e)
z = 5
try:
    z @= 2
except TypeError as e:
    print(e)
print(operator.matmul(a, b), operator.imatmul(I(1), 9), operator.ifloordiv(I(9), 2), operator.itruediv(7, 2))
w = 9
w //= 2
w **= 2
w %= 5
w <<= 2
w >>= 1
w /= 4
print(w)
