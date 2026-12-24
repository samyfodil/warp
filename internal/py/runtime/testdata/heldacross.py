# A builtin's loop holds what it carries from one call into Python to the next, which can collect:
# functools.reduce's result so far, math.sumprod's item of its first input while it asks the second.
import functools
import gc
import math
from fractions import Fraction

log = []


class A:
    def __init__(self, n):
        self.n = n

    def __del__(self):
        log.append('del %d' % self.n)


def collecting(xs):
    for x in xs:
        gc.collect()
        yield x


def step(acc, x):
    log.append('f %d %s' % (x, acc.n if isinstance(acc, A) else acc))
    return A(x)


functools.reduce(step, collecting(range(4)), None)
print(log)
log.clear()
functools.reduce(step, collecting(range(3)))
print(log)


def fracs(n):
    for i in range(1, n + 1):
        gc.collect()
        yield Fraction(1, i)


print(math.sumprod(fracs(4), fracs(4)))
print(math.sumprod(collecting([1, 2.5]), collecting([3, 4])))


class P:
    def __init__(self, n):
        self.n = n

    def __mul__(self, other):
        log.append('mul %d' % self.n)
        return self.n * other

    def __del__(self):
        log.append('del p %d' % self.n)


class Making:
    """An iterator whose items only it made: no generator frame keeps the last one."""

    def __init__(self, make, n):
        self.make, self.i, self.n = make, 0, n

    def __iter__(self):
        return self

    def __next__(self):
        if self.i == self.n:
            raise StopIteration
        self.i += 1
        return self.make(self.i)


def asking(n):
    for i in range(1, n + 1):
        log.append('next q %d' % i)
        gc.collect()
        yield i


# The first input's item outlives the second input's next, which collects.
log.clear()
print(math.sumprod(Making(P, 3), asking(3)), log)


class Left:
    def __mul__(self, other):
        del other
        gc.collect()
        return NotImplemented


class Right:
    def __init__(self, n):
        self.n = n

    def __rmul__(self, other):
        log.append('rmul %d' % self.n)
        return self.n

    def __del__(self):
        log.append('del q %d' % self.n)


# The second input's item outlives the first's __mul__, which lets go of it and collects.
log.clear()
print(math.sumprod(Making(lambda i: Left(), 3), Making(Right, 3)), log)
