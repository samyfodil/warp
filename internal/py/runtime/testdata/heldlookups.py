# A builtin holds what a lookup or call into Python gave it while the next one runs: heapq's items
# as it sifts and pops, insort's key, str.format's field across a nested spec, the getters' items,
# iter(f, sentinel)'s result, a mapping's values as they are stored, Counter's sums, print's write
# method; and a list's slice is measured after its bounds' __index__ and the assigned iterable ran.
# Each Python step collects and makes lists and ints, so a freed object's cell is reused.
import bisect
import collections
import gc
import heapq
import operator

log = []
B = 10 ** 30


def churn():
    gc.collect()
    return [[B + i, [i]] for i in range(100)]


class A:
    def __init__(self, v, tag=None):
        self.v, self.tag = v, tag or str(v)

    def __lt__(self, o):
        churn()
        return self.v < o.v

    def __del__(self):
        log.append('del ' + self.tag)

    def __repr__(self):
        return 'A(%s)' % self.tag


def show(name, f):
    log.clear()
    try:
        res = f()
    except Exception as e:
        res = '%s: %s' % (type(e).__name__, e)
    print(name, res, log)


def heapify():
    h = [A(i) for i in (5, 3, 8, 1, 9, 2, 7)]
    heapq.heapify(h)
    return h


def heappop():
    h = [A(i) for i in (1, 2, 3, 4, 5, 6, 7)]
    return [heapq.heappop(h).v for _ in range(4)], h


def heapreplace():
    h = [A(i) for i in (1, 2, 3, 4, 5)]
    return heapq.heapreplace(h, A(9)), heapq.heappushpop(h, A(8)), h


class Clearing(A):
    def __init__(self, h):
        super().__init__(0, 'clearing')
        self.h = h

    def __lt__(self, o):
        self.h.clear()
        churn()
        return False


def heap_clear():
    h = [A(1), A(2), A(3)]
    h.append(Clearing(h))
    heapq.heapify(h)
    return h


class Dropping(A):
    def __init__(self, h, tag):
        super().__init__(0, tag)
        self.h = h

    def __lt__(self, o):
        self.h.clear()
        del o
        churn()
        return NotImplemented


class Reflected(A):
    def __gt__(self, o):
        log.append('gt ' + self.tag)
        return self.v > o.v


# The other item outlives a comparison that empties the heap and lets go of it, for its reflected
# method.
def heap_reflected():
    h = []
    h.extend([A(1, 'p'), Dropping(h, 'x'), Reflected(5, 'y')])
    heapq.heapify(h)
    return h


class Top(A):
    def __lt__(self, o):
        log.append('lt ' + self.tag)
        return True


class Pushed(Top):
    def __init__(self, h, tag):
        super().__init__(0, tag)
        self.h = h

    def __gt__(self, o):
        self.h.clear()
        del o
        churn()
        return NotImplemented


# heappushpop's top outlives the pushed item's reflected comparison, which is tried first and
# empties the heap.
def pushpop_reflected():
    h = [Top(1, 'top')]
    return heapq.heappushpop(h, Pushed(h, 'pushed'))


show('heapify', heapify)
show('heappop', heappop)
show('heapreplace', heapreplace)
show('heap cleared', heap_clear)
show('heap reflected', heap_reflected)
show('heappushpop reflected', pushpop_reflected)
show('insort key', lambda: (lambda l: (bisect.insort(l, 5, key=lambda v: A(v, 'k%d' % v)), l)[1])([1, 3, 7, 9]))


class P:
    @property
    def x(self):
        return ['fresh', 'x' * 40]


class W:
    def __format__(self, spec):
        churn()
        return ''


show('format nested', lambda: '{0.x:{1}}|{0.x!r:{1}}'.format(P(), W()))


class G:
    @property
    def a(self):
        churn()
        return [A(1, 'ga')]

    @property
    def b(self):
        churn()
        return [A(2, 'gb')]

    def __getitem__(self, i):
        churn()
        return [A(i, 'gi%d' % i)]


show('attrgetter', lambda: operator.attrgetter('a', 'b')(G()))
show('itemgetter', lambda: operator.itemgetter(0, 1)(G()))


class Eq:
    def __init__(self, tag):
        self.tag = tag

    def __eq__(self, o):
        log.append('eq ' + self.tag)
        churn()
        return False

    def __del__(self):
        log.append('del ' + self.tag)

    def __repr__(self):
        return 'Eq(%s)' % self.tag


show('iter sentinel', lambda: next(iter(lambda: [Eq('result')], [Eq('sentinel')])))


class K:
    def __init__(self, n):
        self.n = n

    def __hash__(self):
        churn()
        return self.n

    def __eq__(self, o):
        return isinstance(o, K) and o.n == self.n

    def __repr__(self):
        return 'K%d' % self.n


class M:
    def keys(self):
        return [K(1), K(2)]

    def __getitem__(self, k):
        churn()
        return [A(k.n, 'm%d' % k.n)]


show('dict update', lambda: (lambda d: (d.update(M()), d)[1])({}))
show('dict display', lambda: {**M()})


class Acc:
    def __init__(self, v):
        self.v = v

    def __add__(self, o):
        churn()
        return Acc(self.v + o)

    def __repr__(self):
        return 'Acc(%d)' % self.v


def counter():
    c = collections.Counter()
    k = K(1)
    c[k] = Acc(10)
    c.update([k, k])
    return c


show('counter', counter)


class I(int):
    def __floordiv__(self, o):
        return 'floordiv'

    def __mod__(self, o):
        return 'mod'


show('divmod subclass', lambda: (divmod(I(7), 2.0), divmod(7.5, I(2)), divmod(I(7), I(2))))


class Writer:
    def __init__(self, n):
        self.n = n

    def write(self, s):
        churn()
        log.append('write %d %r' % (self.n, s))


class File:
    n = 0

    def __getattr__(self, name):
        File.n += 1
        log.append('getattr %s' % name)
        return Writer(File.n).write


class Text:
    def __init__(self, s):
        self.s = s

    def __str__(self):
        log.append('str ' + self.s)
        return self.s


show('print', lambda: print(Text('a'), Text('b'), sep='-', file=File()))

L = []


def emptying():
    L.clear()
    yield A(10)


class Emptying:
    def __index__(self):
        L.clear()
        churn()
        return 6


def set_slice():
    L[:] = [A(i) for i in range(8)]
    L[2:5] = emptying()
    return list(L)


def set_extended():
    L[:] = [A(i) for i in range(8)]
    L[::2] = emptying()
    return list(L)


def get_slice():
    L[:] = [A(i) for i in range(8)]
    return L[1:Emptying()]


def del_slice():
    L[:] = [A(i) for i in range(8)]
    del L[1:Emptying()]
    return list(L)


show('set slice', set_slice)
show('set extended slice', set_extended)
show('get slice', get_slice)
show('del slice', del_slice)
