def search(n):
    found = -1
    for i in range(n, 0, -1):
        if i % 7 == 0 and i % 5 == 0:
            found = i
            break
    else:
        found = 0
    return found

def skip(n):
    s = 0
    for i in range(n):
        if i % 3 == 0:
            continue
        s += i
    return s

def wl(n):
    i = 0
    while i < n:
        i += 2
    else:
        i = i * 10
    return i

def logic(a, b):
    c = a < b or a == 3
    d = not c
    e = (a > 1) and (b > 1)
    return c and not d and e

def cmpmix(a, b):
    return (a < b) + (a <= b) * 2 + (a == b) * 4 + (a != b) * 8 + (a > b) * 16 + (a >= b) * 32

print(search(100), search(30), search(10), skip(100), wl(7), wl(0))
print(logic(1, 2), logic(3, 0), logic(2, 2))
print(cmpmix(1, 2), cmpmix(2, 2), cmpmix(3, 2), cmpmix(1.5, 2), cmpmix(2, 1.5))
print(cmpmix(9007199254740993, 9007199254740992.0), cmpmix(-4611686018427387904, 4611686018427387903))

def cmpbits(a, b):
    r = 0
    if a < b:
        r += 1
    if a <= b:
        r += 2
    if a == b:
        r += 4
    if a != b:
        r += 8
    if a > b:
        r += 16
    if a >= b:
        r += 32
    return r

print(cmpbits(1, 2), cmpbits(2, 2), cmpbits(3, 2), cmpbits(1.5, 2), cmpbits(2, 1.5), cmpbits(2.0, 2))
print(cmpbits(9007199254740993, 9007199254740992.0), cmpbits(-4611686018427387904, 4611686018427387903))
print(cmpbits(4294967296, 0), cmpbits(0, 4294967296), cmpbits(-1, 4294967295))
