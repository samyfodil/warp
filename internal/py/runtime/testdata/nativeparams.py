# Parameters the body computes with run the speculative copy as static ints only when they are
# ints; any other argument runs the generic copy from the top (docs/60).


def tri(n):
    t = 0
    i = 0
    while i < n:
        t = t + i * 3
        i = i + 1
    return t


def scale(x, k):
    s = 0
    for i in range(k):
        s = s + x * i
    return s


def half(n):
    t = 0.0
    for i in range(n):
        if i < n // 2:
            t = t + i
        else:
            t = t + i / 3
    return t


def compare(a, b):
    return a < b, a == b, a - b if a != b else 0


for _ in range(3):
    r = [tri(10), tri(10.5), tri(True), tri(2**64 // 2**60), tri(-3)]
    s = [scale(7, 5), scale(2.5, 5), scale(2**70, 3), scale(True, 4), scale(-(2**61), 3)]
    h = [half(9), half(True), half(2**62 // 2**59)]
    c = [compare(1, 2), compare(2.0, 2), compare(2**80, 2**80), compare(True, 0), compare(-(2**62), 2**62 - 1)]
print(r)
print(s)
print(h)
print(c)
try:
    tri("x")
except TypeError as e:
    print("TypeError", e)
