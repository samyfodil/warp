# The iterator a class's __iter__ returns stays alive while a builtin consumes it: no frame holds a
# returned value, and a native iterator's loop collects as it goes.
import itertools


class R(tuple):
    def __iter__(self):
        return itertools.chain(super().__iter__(), (str(i) * 40 for i in range(60)))


t = tuple(R((1, 2, 3)))
print(len(t), t[:3], t[-1][:4])
print(sum(1 for _ in R((4, 5))), len(list(R((7,)))), len(set(R(()))))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
