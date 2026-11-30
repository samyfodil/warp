import os, array, collections, math
for f in (os.getpid, len, [].append, object.__new__, array.array.__new__, collections.deque.__new__, int.__new__, dict.fromkeys, str.maketrans, "a".upper, (1).bit_length, math.sqrt):
    try:
        print(type(f).__name__, f.__self__)
    except AttributeError as e:
        print("ERR", e)
for c in (array.array, collections.deque):
    try:
        c.foo = 1
    except TypeError as e:
        print(e)
    try:
        del c.append
    except TypeError as e:
        print(e)
import select
if hasattr(select, "poll"):
    p = type(select.poll())
    p.foo = 1
    print(p.foo)
    del p.foo


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
