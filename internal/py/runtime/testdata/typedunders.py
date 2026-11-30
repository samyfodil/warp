# A builtin value's dunders are the ones its type's dict has: an operator the type does not define is
# no attribute (CPython's number_operators in test_descr checks exactly this), while a type's own
# dunders bind, as weakref.ref's __init__ and __hash__ do.
import weakref

for v in (1, 1.0, 1j, "a", b"a", [], (), {}, set(), True, None):
    print(type(v).__name__, [n for n in ("__matmul__", "__rmatmul__", "__imatmul__", "__divmod__", "__lshift__", "__neg__", "__len__") if hasattr(v, n)])

class C:
    pass

c = C()
r = weakref.ref(c)
print(type(r.__hash__).__name__, r.__hash__() == hash(c))
print(type(r.__init__).__name__)
