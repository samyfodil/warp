class D:
    def __del__(self):
        print("del", self.n)

def mk(n):
    d = D()
    d.n = n
    return d

def f(x):
    n = len(x)
    m = len([1, 2, 3])
    return n + m

def g(n):
    return isinstance(mk(n), D)

def h(xs):
    t = 0
    for x in xs:
        if isinstance(x, int):
            t += len(xs)
        elif callable(x):
            t += 1
        t += len((x, x))
    return t

t = 0
for i in range(300):
    t += f([1, 2])
    t += h([1, "a", len, 2.5, (1,)])
print(t)
for i in range(3):
    print(g(i))
    print("after", i)
