class acm(classmethod):
    __isabstractmethod__ = True
    def __init__(self, callable):
        callable.__isabstractmethod__ = True
        super().__init__(callable)

class asm(staticmethod):
    pass

class myprop(property):
    def __init__(self, *a, **k):
        super().__init__(*a, **k)
        self.extra = 1

class C:
    @acm
    def make(cls, x):
        return (cls.__name__, x)
    @asm
    def st(x):
        return x * 2
    @myprop
    def p(self):
        return self._p
    @p.setter
    def p(self, v):
        self._p = v

c = C()
print(C.make(1), c.make(2), C.st(3), c.st(4))
c.p = 5
print(c.p, type(C.__dict__['p']).__name__, C.__dict__['p'].extra)
print(isinstance(C.__dict__['make'], classmethod), C.__dict__['make'].__isabstractmethod__)
print(C.__dict__['make'].__func__.__name__, C.__dict__['st'].__func__.__name__)
print(type(C.__dict__['p']).fget is property.fget, C.__dict__['p'].fget.__name__)
class E(property): pass
e = E(lambda self: 7)
class D: q = e
print(D().q, D.q is e)
try:
    D().q = 1
except AttributeError as ex:
    print("AE", ex)
