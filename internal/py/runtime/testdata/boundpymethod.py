class Counter:
    def __init__(self):
        self.n = 0

    def bump(self, by=1):
        self.n += by
        return self.n

    def pair(self, a, b):
        return (self.n, a, b)


def outer(k):
    class K:
        def get(self, x):
            return x + k
    return K()


def run():
    c = Counter()
    bump = c.bump
    pair = c.pair
    get = outer(10).get
    acc = 0
    for i in range(3000):
        acc += bump() + bump(2)
        t = pair(i, "s")
        acc += t[0] + t[1] + get(i)
    print(acc, c.n)
    try:
        pair(1)
    except TypeError as e:
        print("TypeError", e)
    bump = None
    del c
    print("done")


class D:
    def __del__(self):
        print("del D")

    def m(self):
        return 7


def drop():
    f = D().m
    print(f())
    f = None
    print("after")


run()
drop()
