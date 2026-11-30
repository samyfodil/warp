def sq(x):
    return x * x

def total(n, base):
    s = 0
    i = 0
    while i < n:
        s = s + sq(base + i)
        i = i + 1
    return s

def fib(n):
    if n < 2:
        return n
    return fib(n - 1) + fib(n - 2)

print(total(10, 0), total(10, 3037000490), total(3, 10000000000))
print(fib(20), fib(21))
