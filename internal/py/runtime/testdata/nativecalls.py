import sys

def fib(n):
    if n < 2:
        return n
    return fib(n - 1) + fib(n - 2)

def leaf(a, b):
    return a

def mid(a, b):
    return leaf(b, a)

def top(n):
    t = 0
    for i in range(n):
        t = t + mid(i, 1)
    return t

def deep(n):
    if n == 0:
        f = sys._getframe()
        k = 0
        while f is not None and k < 5:
            f = f.f_back
            k += 1
        return sys._getframe(3).f_code.co_name, sys._getframe(2).f_lineno
    return deep(n - 1)

def raiser(n):
    if n == 0:
        raise KeyError(n)
    return raiser(n - 1)

def catcher(n):
    try:
        return raiser(n)
    except KeyError as e:
        tb = e.__traceback__
        lines = []
        while tb is not None:
            lines.append((tb.tb_frame.f_code.co_name, tb.tb_lineno))
            tb = tb.tb_next
        return lines

def rec(n):
    return rec(n + 1)

for i in range(3):
    print(fib(20))
    print(top(1000))
    print(deep(30))
    print(catcher(4))
    try:
        rec(0)
    except RecursionError as e:
        print("RecursionError", e)
x = [1]
def keep(a):
    return a
for i in range(200):
    keep(x)
print(sys.getrefcount(x))
