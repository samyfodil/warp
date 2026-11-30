def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))
r=range(1<<100)
print(type(iter(r)).__name__, type(iter(range(2**62))).__name__, type(iter(range(2**63))).__name__, r[5], r[-1]==(1<<100)-1, (1<<99) in r, r.start, r.stop, r.step, r[1:3], range(0,3)==range(0,3,1), hash(range(0))==hash(range(5,5)), range(0,10,2).count(4), range(10).index(3), repr(range(1<<70, 1<<71, 3)))
try: len(r)
except OverflowError as e: print(e)
print(type(reversed(r)).__name__, next(reversed(r))==(1<<100)-1, bool(r), list(range(2**63-2, 2**63+1)))
class I:
    def __index__(self): return 3
print(range(I()), range(1<<64, (1<<64)+2)[1], list(reversed(range(1<<64, (1<<64)+3))))
try: range(1.5)
except TypeError as e: print(e)
print(r[::-1][0] == (1<<100)-1, r[10:5:-2], range(3)==range(3), range(1,2)==range(1,5,7), hash(range(1,2))==hash(range(1,5,7)), (1<<100) in r, -1 in r, 3.0 in range(5))
print(range(5).count(3), range(5).index(3), range(0, 1<<80, 1<<40).index(1<<41), list(range(-5, 5, 3)), range(-3)[1:] )
print(len(range(-2**62, 2**62-1, 2**61)), list(range(-2**62, 2**62-1, 2**61)), list(range(2**62-1, -2**62, -2**61)))
