import os
class I(int): pass
for v in (2**1000, -1, I(1), True, 1.5, "x", 2**40):
    try: print(os.fstat(v).st_mode != 0)
    except Exception as e: print(type(e).__name__, e)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
