def total(n):
    s = 0
    for i in range(n):
        s += i
    s *= 2
    return s


def ftotal(n):
    x = 0.5
    i = 0
    while i < n:
        x += i
        x *= 1.0
        i += 1
    return x


print(total(100), total(100000), ftotal(1000))

xs = [0, 1, 2, 3, 4, 5, 6, 7, 8, 9]
print(xs[2:5], xs[:3], xs[7:], xs[:], xs[::2], xs[1::3], xs[::-1], xs[8:2:-2])
print(xs[-3:], xs[:-7], xs[-100:100], xs[100:], xs[5:2], xs[-1:-4:-1], xs[3:3])
print(xs[True:], xs[2**70:], xs[-2**70:2], xs[::2**70], xs[::-2**70])
t = (1, 2, 3, 4)
print(t[1:3], t[::-1], t[:], t[:] is t, t[5:])
s = "hello, world"
print(s[:5], s[7:], s[::-1], s[::3], s[-5:-1], s[:] is s, repr(s[3:3]))
u = "héllo wörld"
print(u[1:4], u[::-1], u[-3:])
r = range(0, 20, 3)
print(r[1:4], r[::-1], r[::2], list(r[2:5]), r[100:], len(r[::-3]))
print(range(10, 0, -2)[1:3], list(range(10, 0, -2)[::-1]))

a = list(range(10))
a[2:5] = ["x", "y"]
print(a)
a[:0] = [100, 101]
print(a)
a[len(a):] = (7, 8)
print(a)
a[::2] = "abcdefg"
print(a)
a[1:3] = []
print(a)
a[:] = a
print(a, len(a))
b = [1, 2, 3]
b[5:10] = [9]
print(b)
b[2:1] = [7, 7]
print(b)
b[1:4] = range(3)
print(b)
b[::-1] = [10, 20, 30, 40, 50, 60]
print(b)

ys = [1, 2]
alias = ys
ys += [3, 4]
ys += (5,)
ys += "ab"
print(ys, alias, ys is alias)
zs = [1, 2]
alias = zs
zs *= 3
print(zs, alias is zs)
zs *= 0
print(zs, alias)
tt = (1, 2)
t0 = tt
tt += (3,)
print(tt, t0, tt is t0)
st = "ab"
st *= 3
print(st)
c = [[0, 1], [2, 3]]
c[0] += [9]
c[1][1:] += [8, 7]
print(c)
d = {"k": [1]}
d["k"] += [2]
print(d)
w = [0, 1, 2, 3, 4, 5]
w[1:3] += ["z"]
print(w)

for i, ch in enumerate("abc"):
    print(i, ch)
for i, x in enumerate([10, 20], 5):
    print(i, x)
print(list(enumerate([], 3)), list(enumerate("ab", 2**64)))
print(list(zip([1, 2, 3], "ab")), list(zip()), list(zip(range(3), (4, 5, 6), [7, 8, 9])))
for a1, b1 in zip([1, 2], [3, 4]):
    print(a1 + b1)
print(list(reversed([1, 2, 3])), list(reversed((4, 5))), list(reversed("héy")), list(reversed(range(5))))
print(list(reversed({"a": 1, "b": 2, "c": 3})), list(reversed([])))
it = iter([1, 2, 3])
print(next(it), next(it), next(it), next(it, "done"), next(it, None))
e = enumerate("xy")
print(next(e), iter(e) is e, list(e))
print(any([]), all([]), any([0, 0, 3]), all([1, 2, 0]), any("a"), all([1]))
calls = []
def hit(v):
    calls.append(v)
    return v
print(any([hit(0), hit(1)]), calls)
z = zip([1, 2, 3], [4])
print(list(z), list(z))
