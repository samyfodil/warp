class Stack(list):
    pass


def walk(xs):
    out = []
    for x in reversed(xs):
        out.append(x)
    return out


def shrink(xs):
    seen = []
    for x in reversed(xs):
        seen.append(x)
        if len(xs) > 2:
            xs.pop()
    return seen


def grow(xs):
    seen = []
    for i, x in enumerate(reversed(xs)):
        seen.append(x)
        if i < 3:
            xs.append(100 + i)
    return seen


def nested(rows):
    total = 0
    for row in reversed(rows):
        for x in reversed(row):
            total = total * 3 + x
    return total


data = list(range(10))
for _ in range(50):
    assert walk(data) == data[::-1]
print(walk(data))
print(walk([]), walk([1]), walk(["a", None, 2.5, [1], (2,), {3: 4}, 10**30]))
print(walk(Stack([1, 2, 3])), walk((1, 2, 3)), walk("abc"), walk(range(4)))
for _ in range(20):
    s = shrink(list(range(8)))
print(s)
print(grow(list(range(6))))
rows = [list(range(i)) for i in range(1, 8)]
for _ in range(30):
    t = nested(rows)
print(t)
it = reversed([1, 2, 3])
print(next(it), list(it), list(it))
xs = [1, 2, 3, 4]
it = reversed(xs)
next(it)
xs.clear()
print(list(it))
