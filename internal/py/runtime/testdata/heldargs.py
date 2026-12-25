# A builtin holds what Python returned to it while it calls back into Python, which can collect:
# map's and zip's items while the next iterator's __next__ runs, filter's item across the predicate
# and its answer's __bool__, iter(callable, sentinel)'s result across the sentinel's __eq__,
# attrgetter's and itemgetter's values while the next lookup runs, a deque comparison's items
# across __eq__, and an exception group's derived part across the __notes__ lookup.
import collections
import gc
import operator

log = []


class A:
    def __init__(self, n):
        self.n = n

    def __del__(self):
        log.append('del %d' % self.n)


class Making:
    """An iterator whose items only it made, collecting before it makes each."""

    def __init__(self, make, n, tag=None):
        self.make, self.i, self.n, self.tag = make, 0, n, tag

    def __iter__(self):
        return self

    def __next__(self):
        if self.i == self.n:
            raise StopIteration
        self.i += 1
        if self.tag:
            log.append('next %s %d' % (self.tag, self.i))
        gc.collect()
        return self.make(self.i)


class Truth:
    def __init__(self, v):
        self.v = v

    def __bool__(self):
        log.append('bool')
        gc.collect()
        return self.v


def show(name, v):
    print(name, v, log)
    log.clear()


class Plain:
    def __init__(self, n):
        self.n = n


def pair(a, b):
    log.append('call %d %d' % (a.n, b.n))
    return a.n + b.n


show('map', list(map(pair, Making(A, 2), Making(lambda i: Plain(10 + i), 2, 'q'))))

for strict in False, True:
    z = list(zip(Making(A, 2), Making(lambda i: A(10 + i), 2, 'q'), strict=strict))
    show('zip', [(a.n, b.n) for a, b in z])
    del z
    show('zip del', strict)

kept = list(filter(lambda a: Truth(a.n % 2 == 1), Making(A, 3)))
show('filter', [a.n for a in kept])
del kept
show('filter del', None)


class Counter:
    def __init__(self, make):
        self.make, self.i = make, 0

    def __call__(self):
        self.i += 1
        gc.collect()
        return self.make(self.i)


class Item(A):
    def __eq__(self, other):
        log.append('item eq')
        return NotImplemented


class Stop:
    def __eq__(self, other):
        log.append('eq %d' % other.n)
        return Truth(other.n == 3)


# The sentinel compares first, with the result it is given held.
got = list(iter(Counter(Item), Stop()))
show('iter', [a.n for a in got])
del got
show('iter del', None)
it = iter([1, 2])
show('iter stop', list(iter(lambda: next(it), 0)))


class Lookup:
    def __getitem__(self, k):
        log.append('getitem %d' % k)
        gc.collect()
        return A(k)

    def __getattr__(self, name):
        log.append('getattr %s' % name)
        gc.collect()
        return A(len(name))


t = operator.itemgetter(1, 2, 3)(Lookup())
show('itemgetter', [a.n for a in t])
del t
show('itemgetter del', None)
t = operator.attrgetter('a', 'bb', 'ccc')(Lookup())
show('attrgetter', [a.n for a in t])
del t
show('attrgetter del', None)


class E:
    def __init__(self, n):
        self.n = n

    def __eq__(self, other):
        log.append('eq %d %d' % (self.n, other.n))
        return Clearing()

    def __lt__(self, other):
        log.append('lt %d %d' % (self.n, other.n))
        return 'less'

    def __del__(self):
        log.append('del e %d' % self.n)


class Clearing:
    def __bool__(self):
        log.append('bool')
        d1.clear()
        d2.clear()
        gc.collect()
        return False


# The items of the first unequal pair are held through __eq__'s answer, which empties both deques,
# and the ordering, whose answer is the comparison's truth.
d1, d2 = collections.deque([E(1)]), collections.deque([E(2)])
show('deque', d1 < d2)


class G(ExceptionGroup):
    def derive(self, excs):
        log.append('derive %d' % len(excs))
        return G(self.message, excs)

    @property
    def __notes__(self):
        log.append('notes')
        gc.collect()
        return self.__dict__.get('notes', ['n'])

    @__notes__.setter
    def __notes__(self, v):
        log.append('set notes')
        self.__dict__['notes'] = v

    def __del__(self):
        log.append('del G %d' % len(self.exceptions))


g = G('m', [ValueError(1), TypeError(2)])
match, rest = g.split(ValueError)
show('split', (len(match.exceptions), len(rest.exceptions), match.__notes__, rest.__notes__))
del match, rest
show('split del', None)
