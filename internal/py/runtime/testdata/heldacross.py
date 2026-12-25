# A builtin's loop holds what it carries from one call into Python to the next, which can collect:
# functools.reduce's result so far, math.sumprod's item of its first input while it asks the second,
# a mapping's item while its key hashes, a format field's value while its spec's fields are looked
# up, zip's and map's items while the next iterator steps, filter's item while its test runs, and
# itemgetter's and attrgetter's results while the next is looked up.
import functools
import gc
import math
import operator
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


class Key:
    """A key whose hash runs Python that collects."""

    def __init__(self, n):
        self.n = n

    def __hash__(self):
        gc.collect()
        return self.n

    def __eq__(self, other):
        return isinstance(other, Key) and other.n == self.n


class Mapping:
    """A mapping whose items only it made: nothing else holds the one __getitem__ returns."""

    def keys(self):
        log.append('keys')
        return [Key(i) for i in range(3)]

    def __getitem__(self, k):
        log.append('get %d' % k.n)
        return A(k.n)


def update():
    d = {}
    d.update(Mapping())
    return d


# Each item outlives its key's hash, which collects, as the dict stores it.
for make in (lambda: dict(Mapping()), lambda: {**Mapping()}, lambda: {'z': A(9), **Mapping()}, update):
    log.clear()
    d = make()
    log.append('made')
    print(sorted(v.n for v in d.values()), log)
    del d


class Field:
    def __init__(self, name):
        self.name = name

    def __format__(self, spec):
        gc.collect()
        log.append('format %s %r' % (self.name, spec))
        return self.name

    def __del__(self):
        log.append('del field %s' % self.name)

    def __str__(self):
        gc.collect()
        return Field('str ' + self.name).name

    @property
    def attr(self):
        gc.collect()
        return Field(self.name + '.attr')


class Width(Field):
    def __format__(self, spec):
        gc.collect()
        return '8'


class Fields:
    def __getitem__(self, k):
        log.append('get %s' % k)
        gc.collect()
        return Width(k) if k == 'w' else Field(k)


# A field's value outlives the lookups its spec's own fields make, until it is formatted; one
# converted first is let go of once it is.
for fmt in ('{a:{b}} {c}', '{a.attr:{b.attr}>{c}}', '{a!s:>{w}}|'):
    log.clear()
    print(repr(fmt.format_map(Fields())), log)


class Named:
    """What only the iterator made: the item it hands out is held by nothing else."""

    def __init__(self, name):
        self.name = name


class Naming:
    def __init__(self, tag, n):
        self.tag, self.i, self.n = tag, 0, n

    def __iter__(self):
        return self

    def __next__(self):
        gc.collect()
        if self.i == self.n:
            raise StopIteration
        self.i += 1
        return Named('%s%d' % (self.tag, self.i))


# The first input's item outlives the next input's __next__, which collects.
print([(a.name, b.name) for a, b in zip(Naming('a', 2), Naming('b', 2))])
print([(a.name, b.name, c.name) for a, b, c in zip(Naming('a', 2), Naming('b', 2), Naming('c', 2), strict=True)])
print(list(map(lambda a, b: (a.name, b.name), Naming('a', 2), Naming('b', 2))))


class Truthy:
    def __bool__(self):
        gc.collect()
        return True


# filter's item outlives its test's result's __bool__, which collects.
log.clear()
print([x.n for x in filter(lambda x: Truthy(), Making(A, 3))], log)


class Items:
    def __getitem__(self, i):
        gc.collect()
        return Named('item%d' % i)

    def __getattr__(self, name):
        gc.collect()
        return Named('attr ' + name)


# Each result outlives the next one's lookup, which collects.
print([x.name for x in operator.itemgetter(0, 1, 2)(Items())])
print([x.name for x in operator.attrgetter('a', 'b', 'c')(Items())])
