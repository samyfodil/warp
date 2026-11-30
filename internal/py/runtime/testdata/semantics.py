def fact(n):
    r = 1
    i = 2
    while i <= n:
        r = r * i
        i += 1
    return r

def mods(a, b):
    return a % b * 1000 + a // b

def f(x):
    return x / 3

print(fact(25), fact(5))
print(mods(-7, 3), mods(7, -3), mods(-7, -3), mods(7, 3))
print(f(10), f(9), 1.5 * 2, 10 // 4, -10 // 4)
print(1 < 2 < 3, 3 < 2 < 1, 1 == 1.0, 1 if False else 7)
print(2 < 3 and 4, 0 or 5, not 0, -(-4611686018427387904))
