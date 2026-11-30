# sort lets go of what each comparison made: a key whose __lt__ returns a large fresh object
# sorts in bounded memory.
class K:
    def __init__(self, v):
        self.v = v

    def __lt__(self, other):
        return [self.v] * 8000 if self.v < other.v else []


xs = [K(i * 337 % 1009) for i in range(1009)]
ys = sorted(xs)
print(all(ys[i].v <= ys[i + 1].v for i in range(len(ys) - 1)))
xs.sort(key=lambda k: K(-k.v))
print(xs[0].v, xs[-1].v)
print(sorted([(i % 7, str(i)) for i in range(50)])[:3])


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
