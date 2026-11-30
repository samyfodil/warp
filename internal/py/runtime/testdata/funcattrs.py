def odd(n):
    c = 0
    for i in range(n):
        c += i % 2
    return c


print(odd(77))


def counted(f):
    def wrapper(*args):
        wrapper.calls += 1
        return f(*args)
    wrapper.calls = 0
    wrapper.__name__ = f.__name__
    wrapper.__doc__ = f.__doc__
    wrapper.__wrapped__ = f
    return wrapper


@counted
def add(a, b):
    "Add two numbers."
    return a + b


print(add(1, 2), add(3, 4), add.calls, add.__name__, add.__doc__, add.__wrapped__(5, 5), add.__qualname__)
odd.tag = "parity"
print(odd.tag, odd.__dict__, getattr(odd, "missing", None), hasattr(odd, "tag"))
del odd.__dict__["tag"]
print(hasattr(odd, "tag"))
lam = lambda: 0
lam.kind = "lambda"
print(lam.kind, sorted(vars(lam)))


def abstract(f):
    f.__isabstractmethod__ = True
    return f


@abstract
def m():
    pass


print(getattr(m, "__isabstractmethod__", False), getattr(odd, "__isabstractmethod__", False))
