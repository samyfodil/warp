# heapq's sifts keep every item in the list, swapping it with its parent or child, and hold the two
# items they compare and the one they return across __lt__, which can collect or change the list:
# _heapq's siftdown and siftup, the max-heap variants heapq.py takes from it, and its heapify, which
# past 2500 items sifts children just before their parents. bisect.insort holds the key of the item
# it inserts across the search.
import bisect
import gc
import heapq

log = []


class H:
    def __init__(self, n):
        self.n = n

    def __lt__(self, other):
        gc.collect()
        return self.n < other.n

    def __del__(self):
        log.append('del %d' % self.n)


def show(name, v):
    print(name, v, log)
    log.clear()


def ns(h):
    return [x.n for x in h]


def settled():
    # What died once an error let go of the heap, sorted: heapq.py's frames in the traceback hold
    # items too, and the order they let go of them in is not what this tests.
    print('del', sorted(log))
    log.clear()


h = [H(5), H(1), H(4), H(2), H(3)]
heapq.heapify(h)
show('heapify', ns(h))
while h:
    x = heapq.heappop(h)
    n = x.n
    del x
    show('heappop', n)

h = []
for i in 3, 1, 2:
    heapq.heappush(h, H(i))
show('heappush', ns(h))
x = heapq.heapreplace(h, H(9))
show('heapreplace', (x.n, ns(h)))
del x
show('heapreplace del', None)
x = heapq.heappushpop(h, H(0))
show('heappushpop', (x.n, ns(h)))
del x
show('heappushpop del', None)
x = heapq.heappushpop(h, H(8))
show('heappushpop', (x.n, ns(h)))
del x
del h
show('del', None)

h = [H(1), H(5), H(3), H(4), H(2)]
heapq._heapify_max(h)
show('heapify max', ns(h))
x = heapq._heappop_max(h)
show('heappop max', (x.n, ns(h)))
del x
x = heapq._heapreplace_max(h, H(0))
show('heapreplace max', (x.n, ns(h)))
del x
del h
show('del', None)
show('nlargest', heapq.nlargest(2, [3, 1, 4, 1, 5], key=lambda v: H(v).n))


class Clearing(H):
    def __lt__(self, other):
        heap.clear()
        gc.collect()
        return True


# A comparison that empties the heap: the compared items live through it, and the sift stops.
for op in 'heappush', 'heappop':
    heap = [Clearing(i) for i in (1, 2, 3)]
    try:
        if op == 'heappush':
            heapq.heappush(heap, Clearing(0))
        else:
            heapq.heappop(heap)
    except (RuntimeError, IndexError) as e:
        show(op, '%s: %s' % (type(e).__name__, e))
    del heap
    settled()


class Emptying:
    """A __lt__ or __gt__ whose lookup empties the heap: the item it is looked up on is __get__'s
    argument, the other one only the sift's. The comparison it answers holds neither."""

    def __init__(self, op):
        self.op = op

    def __get__(self, obj, typ):
        heap.clear()
        gc.collect()
        n, op = obj.n, self.op

        def cmp(other):
            log.append('cmp %d %d' % (n, other.n))
            return op(n, other.n)
        return cmp


class G(H):
    __lt__ = Emptying(lambda a, b: a < b)


class Reflected(G):
    __gt__ = Emptying(lambda a, b: a > b)


for op in 'heappush', 'heappop', 'heappushpop':
    heap = [G(i) for i in (1, 2, 3, 4)]
    try:
        if op == 'heappush':
            heapq.heappush(heap, G(0))
        elif op == 'heappop':
            heapq.heappop(heap)
        else:
            heapq.heappushpop(heap, Reflected(5))
    except (RuntimeError, IndexError) as e:
        show(op, '%s: %s' % (type(e).__name__, e))
    del heap
    settled()


class Counted:
    seen = 0

    def __init__(self, n):
        self.n = n

    def __lt__(self, other):
        Counted.seen = (Counted.seen * 31 + self.n * 7 + other.n) % 1000003
        return self.n < other.n


big = [Counted((i * 7919) % 3001) for i in range(3001)]
heapq.heapify(big)
print('big heapify', Counted.seen, [c.n for c in big[:8]])
Counted.seen = 0
heapq._heapify_max(big)
print('big heapify max', Counted.seen, [c.n for c in big[:8]])
del big

# The max-heap functions are _heapq's: its errors for a heap that is not a list, or that a comparison
# empties, and a list subclass taken as the heap.
for fn, args in ((heapq._heapify_max, ((3, 1),)), (heapq._heappop_max, ('ab',)),
                 (heapq._heapreplace_max, ({}, 1)), (heapq.heappush, ((), 1))):
    try:
        fn(*args)
    except (TypeError, AttributeError, KeyError) as e:
        print(fn.__name__, type(e).__name__, e)
for op in heapq._heappop_max, heapq._heapreplace_max:
    heap = [Clearing(i) for i in (3, 2, 1)]
    try:
        op(heap) if op is heapq._heappop_max else op(heap, Clearing(0))
    except (RuntimeError, IndexError) as e:
        show(op.__name__, '%s: %s' % (type(e).__name__, e))
    del heap
    settled()


class Heap(list):
    pass


h = Heap([3, 1, 2])
heapq.heapify(h)
heapq.heappush(h, 0)
heapq._heapify_max(h)
print('subclass', type(h).__name__, h, heapq._heappop_max(h), h)


class K:
    def __init__(self, n):
        self.n = n

    def __lt__(self, other):
        log.append('lt %d %d' % (self.n, other.n))
        gc.collect()
        return self.n < other.n

    def __del__(self):
        log.append('del k %d' % self.n)


a = [H(1), H(3)]
bisect.insort(a, H(2), key=lambda x: K(x.n))
show('insort', ns(a))
del a
show('insort del', None)
