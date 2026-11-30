import itertools as it
import functools
import operator
from functools import reduce, partial, lru_cache


def tri(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(tri(64))
print(list(it.islice(it.count(10, 5), 4)), list(it.islice(it.cycle("ab"), 5)), list(it.repeat("x", 3)), list(it.islice(it.repeat(0), 2)))
print(list(it.accumulate([1, 2, 3, 4])), list(it.accumulate([1, 2, 3], operator.mul)), list(it.accumulate([1, 2], initial=100)))
print(list(it.chain("ab", [1, 2], ())), list(it.chain.from_iterable(["xy", "z"])), list(it.compress("abcd", [1, 0, 1, 0])))
print(list(it.dropwhile(lambda x: x < 3, [1, 2, 3, 1])), list(it.takewhile(lambda x: x < 3, [1, 2, 3, 1])), list(it.filterfalse(None, [0, 1, 0, 2])))
print(list(it.islice("abcdefg", 2, 6, 2)), list(it.islice(range(10), 3)), list(it.starmap(pow, [(2, 3), (3, 2)])))
print(list(it.zip_longest("ab", [1, 2, 3], fillvalue="-")), list(it.product("ab", repeat=2)), list(it.product([1, 2], "xy")))
print(list(it.permutations("abc", 2)), len(list(it.permutations(range(4)))), list(it.combinations("abcd", 2)), list(it.combinations_with_replacement("ab", 2)))
print(list(it.pairwise([1, 2, 3, 4])), list(it.batched("abcdefg", 3)), [(k, list(g)) for k, g in it.groupby("aaabccdd")])
print([(k, len(list(g))) for k, g in it.groupby([1, 3, 2, 4, 5, 7], key=lambda v: v % 2)])
print(reduce(operator.add, [1, 2, 3, 4]), reduce(lambda a, b: a * b, [1, 2, 3], 10), partial(pow, 2)(10), partial(int, base=2)("101"))
p = partial(sorted, key=len)
print(p(["ccc", "a", "bb"]), p(["bb", "a"], reverse=True))


@lru_cache(maxsize=None)
def fib(n):
    return n if n < 2 else fib(n - 1) + fib(n - 2)


@functools.cache
def double(x):
    return x * 2


@functools.lru_cache
def ident(x):
    return x


print(fib(80), double(21), ident("i"), sorted(["b", "A", "c"], key=functools.cmp_to_key(lambda a, b: (a.lower() > b.lower()) - (a.lower() < b.lower()))))


@functools.total_ordering
class Version:
    def __init__(self, n):
        self.n = n

    def __eq__(self, other):
        return self.n == other.n

    def __lt__(self, other):
        return self.n < other.n


a, b = Version(1), Version(2)
print(a < b, a <= b, a > b, a >= b, b >= a, a <= Version(1))


def wrapper_of(fn):
    @functools.wraps(fn)
    def w(*args):
        return fn(*args) + 1
    return w


print(wrapper_of(lambda v: v * 10)(4))
print(operator.add(2, 3), operator.mul("ab", 2), operator.neg(5), operator.not_(0), operator.lt(1, 2), operator.contains([1, 2], 2), operator.truediv(7, 2))
getter = operator.itemgetter(1)
multi = operator.itemgetter(0, 2)
print(getter([5, 6, 7]), multi("abc"), sorted([(1, "b"), (2, "a")], key=operator.itemgetter(1)), operator.attrgetter("n")(a), operator.methodcaller("upper")("q"), operator.methodcaller("split", ",")("a,b"))
