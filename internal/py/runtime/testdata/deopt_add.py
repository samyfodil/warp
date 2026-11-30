def grow(n):
    x = 1
    i = 0
    while i < n:
        x = x + x
        i += 1
    return x

def shrink(n):
    x = -1
    for i in range(n):
        x = x - x - x
        x = x + x - x
    return x

print(grow(10), grow(61), grow(62), grow(70))
print(shrink(5), shrink(64))
