class B:
    p = property(lambda s: 1)
try: del B().p
except AttributeError as e: print(e)
try: B().p = 3
except AttributeError as e: print(e)
B.q = property(lambda s: 2)
try: del B().q
except AttributeError as e: print(e)
try: B().q = 3
except AttributeError as e: print(e)
class A:
    @property
    def p(self): return 1
    @p.deleter
    def p(self): print("deleted")
del A().p


# A numeric function, so the stress modes have native code to run.
def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
