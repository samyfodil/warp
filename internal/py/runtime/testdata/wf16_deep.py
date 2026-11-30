import sys

def fib(n):
    if n < 2:
        return n
    return fib(n - 1) + fib(n - 2)

def ack(m, n):
    if m == 0:
        return n + 1
    if n == 0:
        return ack(m - 1, 1)
    return ack(m - 1, ack(m, n - 1))

def even(n):
    return True if n == 0 else odd(n - 1)

def odd(n):
    return False if n == 0 else even(n - 1)

def depth(n, acc):
    if n == 0:
        return acc
    return depth(n - 1, acc + [n]) if n % 50 == 0 else depth(n - 1, acc)

def a(x): return b(x + 1, "a")
def b(x, tag): return c(x * 2, tag + "b", [x])
def c(x, tag, lst): return d(x - 3, lst + [tag], {"k": x})
def d(x, lst, dct): return e(x, *lst, **dct)
def e(x, *args, **kw): return (x, args, sorted(kw.items()))

def objs(n, o):
    if n == 0:
        return o
    return objs(n - 1, (o, n))

def tup(n):
    return n, str(n), [n] * 2

def many(a, b, c, d, e, f, g, h, i, j):
    return a + b + c + d + e + f + g + h + i + j

def passthru(*args):
    return many(*args)

print(fib(18))
print(ack(2, 3))
print(even(300), odd(301), even(7))
print(depth(400, []))
print(a(5))
o = objs(100, None)
n = 0
while o is not None:
    o = o[0]
    n += 1
print(n)
print([tup(i) for i in range(3)])
print(many(1, 2, 3, 4, 5, 6, 7, 8, 9, 10))
print(passthru(*range(10)))
total = 0
for i in range(300):
    total += fib(i % 7) + many(i, 1, 2, 3, 4, 5, 6, 7, 8, 9)
print(total)
s = 0
for i in range(2000):
    s += even(i % 10)
print(s)
print(depth(900, []))
