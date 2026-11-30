def lead(n):
    t = 0
    for i in range(n):
        t += i * 2
    return t


print(lead(40))
print(all(any(n == k for k in [1, 2]) for n in [1, 2]))
print([list(n + k for k in range(2)) for n in range(2)])
f = lambda names: all(any(n in k for k in ["ab"]) for n in names)
print(f("ab"))
g = (x for x in (y * 2 for y in range(3)))
print(list(g))
print(list((n, k) for n in range(2) for k in (n * 10 + j for j in range(2))))
fs = [lambda: i for i in range(3)]
print([f() for f in fs])
print({k: (lambda: k)() for k in "ab"})
def outer():
    return [[(lambda: (x, y))() for y in range(2)] for x in range(2)]
print(outer())
print([n for n in range(3)], n if False else "ok")
def gen_in_func(xs):
    return list(all(c in w for c in "a") for w in xs)


print(gen_in_func(["ab", "b"]))
adders = {k: (lambda v: v + k) for k in range(3)}
print([adders[k](10) for k in adders])
