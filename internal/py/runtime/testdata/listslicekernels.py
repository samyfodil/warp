# List slices with any step, and slice stores of the same length, in loops hot enough for machine code.


class D:
    def __init__(self, n):
        self.n = n

    def __del__(self):
        print("del", self.n)

    def __repr__(self):
        return "D%d" % self.n


def gets(xs):
    out = []
    for st in (None, 1, 2, 3, -1, -2, -3, 100, -100):
        for lo in (None, -20, -3, 0, 2, 5, 20):
            for hi in (None, -20, -2, 0, 3, 7, 20):
                out.append(xs[lo:hi:st])
    return out


xs = list(range(8))
for _ in range(3):
    r = gets(xs)
print(len(r), r[:12], r[-12:])
print(sum(len(s) for s in r))
try:
    xs[::0]
except ValueError as e:
    print("ValueError", e)
big = 1 << 62
print(xs[::big], xs[::-big], xs[big::-1], xs[-big::-1])

objs = [D(i) for i in range(4)]
for _ in range(50):
    r = objs[::-1]
    s = objs[1::2]
print(r, s)
del r, s


def flip(perm):
    k = perm[0]
    flips = 0
    while k:
        perm[:k + 1] = perm[k::-1]
        flips += 1
        k = perm[0]
    return flips


total = 0
for i in range(300):
    p = [(i * 7 + j * 3) % 9 for j in range(9)]
    p = list(dict.fromkeys(p + list(range(9))))
    total += flip(p)
print("flips", total)

ys = list(range(10))
for i in range(40):
    ys[2:5] = (i, i + 1, i + 2)
    ys[-3:] = [i, i, i]
    ys[5:2] = []
    ys[8:100] = ys[0:2]
print(ys)
ys[:] = ys
print(ys)
ys[1:3] = [1, 2, 3]
print(ys)
ys[0:2] = "ab"
print(ys)
ys[::2] = range(len(ys[::2]))
print(ys)

zs = [D(10), D(11), D(12)]
keep = zs[0]
for i in range(30):
    zs[0:2] = [keep, D(100 + i)]
print("before", zs)
zs[0:3] = [D(200), D(201), D(202)]
print("after")
del keep
print("end", zs)
