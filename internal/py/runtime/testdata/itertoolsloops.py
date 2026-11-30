# itertools loops that run as long as their input inside one next() (chain over empty iterables,
# compress, dropwhile and filterfalse skipping) let go of each skipped item and collect as the
# interpreter does, so a long run neither grows without bound nor loses what it still needs.
from itertools import chain, compress, count, dropwhile, filterfalse, islice

N = 5000
it = chain.from_iterable(() for unused in range(N))
try:
    next(it)
except StopIteration:
    print("chain exhausted")
print(next(compress(range(N), (i == N - 1 for i in range(N)))))
print(next(dropwhile(lambda x: x < N, count())))
print(next(filterfalse(lambda x: x < N, count())))
print(list(islice(chain([(1,)] * 3, ([i] for i in range(3))), 6)))
print(list(chain.from_iterable([[], [], [(i, str(i))] , []] for i in range(3))))
print(sum(1 for _ in filterfalse(lambda t: t[0] % 7, ((i, [i] * 3) for i in range(N)))))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
