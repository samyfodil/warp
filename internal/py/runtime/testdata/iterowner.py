# iter() and reversed() of an instance of a builtin's subclass iterate the instance, as the builtin's
# tp_iter and __reversed__ do: the iterator keeps the instance alive until the iteration ends, then
# lets go of it, and iter()'s reduces to the instance (test.support.check_free_after_iterating).
import sys


def check(name, cls, args, make=iter):
    class A(cls):
        def __del__(self):
            nonlocal done
            done = True
            try:
                next(it)
            except StopIteration:
                pass
            except NameError:
                print(name, "finalized before iter() returned")

    done = False
    it = make(A(*args))
    first = next(it, None)
    alive = not done
    list(it)
    print(name, first is not None, alive, done)


for name, cls, args in [("list", list, ([1, 2],)), ("tuple", tuple, ((1, 2),)), ("set", set, ({1, 2},)),
                        ("frozenset", frozenset, ({1, 2},)), ("dict", dict, ({1: 2, 3: 4},)), ("str", str, ("ab",)),
                        ("bytes", bytes, (b"ab",)), ("bytearray", bytearray, (b"ab",))]:
    check(name, cls, args)
check("reversed list", list, ([1, 2],), reversed)
check("reversed dict", dict, ({1: 2, 3: 4},), reversed)


class L(list):
    pass


class T(tuple):
    pass


lst = L([1, 2, 3])
before = sys.getrefcount(lst)
it = iter(lst)
print("count held", sys.getrefcount(lst) - before)
next(it)
f, (seq,), state = it.__reduce__()
print(type(seq).__name__, seq is lst, state)
it2 = f(seq)
it2.__setstate__(state)
del seq
print(type(it2).__name__, list(it2), list(it))
del it2
print("count after the end", sys.getrefcount(lst) - before)
t = iter(T((4, 5)))
print(type(t.__reduce__()[1][0]).__name__, list(t), t.__reduce__())
