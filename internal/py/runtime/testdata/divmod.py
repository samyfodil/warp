def mods(a, b):
    return a % b * 1000 + a // b

def fdiv(a, b):
    return a / b

def floats(n):
    x = 0.0
    for i in range(1, n):
        x = x + 1.0 / i - i * 0.5 / n
    return x

for a in range(-7, 8, 3):
    for b in range(-3, 4):
        if b != 0:
            print(a, b, mods(a, b), fdiv(a, b))
print(floats(1000))
print(fdiv(1, 3), fdiv(-1, 3), fdiv(9007199254740993, 1), fdiv(2, 4611686018427387903))
