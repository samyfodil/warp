class K:
    def __init__(self, n):
        self.n = n
    def __repr__(self):
        print("repr", self.n)
        return "K(%d)" % self.n
    def __hash__(self):
        return self.n
def g():
    return K(1)
    yield
try:
    next(g())
except StopIteration as e:
    print("stop", e.value.n)
try:
    {}[K(2)]
except KeyError as e:
    print("key", e.args[0].n)
import contextvars
v = contextvars.ContextVar("v")
try:
    contextvars.copy_context()[v]
except LookupError:
    print("lookup")
print(str(StopIteration(K(3))))

def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
