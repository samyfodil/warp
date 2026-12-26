# A builtin holds what it converted or fetched through Python while the next conversion or call
# runs: range's and enumerate's __index__ results, zip's and map's iterators and items, filter's
# item across its test's __bool__, math.prod's and accumulate's items and bisect's key result across
# a reflected method; and __index__, __int__ and __complex__ results are taken as CPython takes them.
# Each step collects and makes ints of the same size, so a freed one is reused.
import bisect
import gc
import itertools
import math
import warnings

log = []
B = 10 ** 30


def churn():
    gc.collect()
    return [B + i for i in range(100)]


class Idx:
    """__index__ makes a fresh int, base + n."""

    def __init__(self, n, base=B):
        self.n, self.base = n, base

    def __index__(self):
        log.append('index %d' % self.n)
        churn()
        return self.base + self.n


class D:
    def __init__(self, tag):
        self.tag = tag

    def __del__(self):
        log.append('del ' + self.tag)

    def __repr__(self):
        return 'D(%s)' % self.tag


class Making:
    """An iterator of fresh objects, make(i), that collects before making each."""

    def __init__(self, make, n):
        self.make, self.i, self.n = make, 0, n

    def __iter__(self):
        return self

    def __next__(self):
        if self.i == self.n:
            raise StopIteration
        self.i += 1
        churn()
        return self.make(self.i)


class Src:
    """An iterable whose __iter__ collects and makes a fresh iterator of Ds."""

    def __init__(self, tag):
        self.tag = tag

    def __iter__(self):
        log.append('iter ' + self.tag)
        churn()
        return Making(lambda i: D('%s%d' % (self.tag, i)), 2)


def show(name, f):
    log.clear()
    try:
        res = f()
    except Exception as e:
        res = '%s: %s' % (type(e).__name__, e)
    print(name, res, log)


def bounds(r):
    return r.start - B, r.stop - B, r.step, r[1] - B


show('range', lambda: bounds(range(Idx(1), Idx(9), Idx(3, 0))))
show('range len', lambda: len(range(Idx(1, -B), Idx(9))))
show('enumerate', lambda: [(i - B, x) for i, x in enumerate(Src('e'), Idx(1))])
show('zip', lambda: list(zip(Src('a'), Src('b'))))
show('map', lambda: list(map(lambda x, y: (x, y), Src('a'), Src('b'))))


class Truth:
    def __init__(self, b):
        self.b = b

    def __bool__(self):
        log.append('bool')
        churn()
        return self.b


show('filter', lambda: list(filter(lambda x: Truth(x.tag != 'f1'), Making(lambda i: D('f%d' % i), 3))))


class Left:
    def __init__(self, n):
        self.n = n

    def __mul__(self, other):
        del other
        churn()
        return NotImplemented

    __lt__ = __mul__

    def __del__(self):
        log.append('del left %d' % self.n)


class Right:
    def __init__(self, n):
        self.n = n

    def __rmul__(self, other):
        log.append('rmul %d' % self.n)
        return Left(self.n + 1)

    def __gt__(self, other):
        log.append('gt %d' % self.n)
        return self.n > other.n

    def __del__(self):
        log.append('del right %d' % self.n)


# The item outlives the product's __mul__, which lets go of it and collects; each product and item
# die once the next product is made.
show('prod', lambda: math.prod(Making(Right, 3), start=Left(0)).n)


def key(x):
    log.append('key %d' % x)
    return Right(x)


# The key's result outlives the comparison's __lt__, which lets go of it and collects.
show('bisect', lambda: bisect.bisect([1, 2, 3], Left(2), key=key))


class Rights:
    def __len__(self):
        return 3

    def __getitem__(self, i):
        return Right(i + 1)


# So does an item the sequence makes, with no key.
show('bisect items', lambda: bisect.bisect(Rights(), Left(2)))


class Num(D):
    def __init__(self, v):
        super().__init__(str(v))
        self.v = v

    def __add__(self, other):
        log.append('add %s %s' % (self.tag, other.tag))
        return Num(self.v + other.v)


# Each item dies after its addition, then the total before it.
show('accumulate', lambda: [n.v for n in itertools.accumulate(Making(Num, 3))])


class IS(int):
    pass


class IndexSub:
    def __index__(self):
        churn()
        return IS(B + 5)


class IntSub:
    def __int__(self):
        churn()
        return IS(B + 7)


class IntBad:
    def __int__(self):
        return 'x'


def warned(f):
    def run():
        with warnings.catch_warnings(record=True) as ws:
            warnings.simplefilter('always')
            res = f()
        return res, [(w.category.__name__, str(w.message)) for w in ws]
    return run


show('index subclass', warned(lambda: (lambda r: (r.start - B, r.stop - B))(range(IndexSub(), Idx(9)))))
show('index subclass item', warned(lambda: ['a', 'b', 'c'][IS(1)]))
show('int subclass', warned(lambda: (type(int(IntSub())).__name__, int(IntSub()) - B, '%d' % IntSub())))
show('int bad', lambda: int(IntBad()))
show('%d bad', lambda: '%d' % IntBad())


class Cx:
    def __init__(self, v):
        self.v = v

    def __complex__(self):
        return complex(self.v, 1)

    def __float__(self):
        return float(self.v)


show('complex', lambda: (complex(Cx(1), Cx(2)), complex(Cx(1)), complex(1, Cx(2)), complex(1j, 2j)))
