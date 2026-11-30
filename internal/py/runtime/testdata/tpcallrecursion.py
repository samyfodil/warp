# A call of an instance through __call__ counts against the C recursion limit
# (_PyObject_MakeTpCall), so a class whose __call__ is one of its instances raises RecursionError
# instead of overflowing the host's stack (test_descr's test_recursive_call).


class A(object):
    pass


A.__call__ = A()
try:
    A()()
except RecursionError as e:
    print("RecursionError", e)
try:
    A()(x=1)
except RecursionError as e:
    print("RecursionError", e)


class B:
    def __call__(self, n):
        return n if n == 0 else self(n - 1)


print(B()(500))
print(A.__call__.__class__ is A)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
