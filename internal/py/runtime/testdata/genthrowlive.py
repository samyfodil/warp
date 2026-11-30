class CM:
    async def __aenter__(self):
        return self

    async def __aexit__(self, typ, val, tb):
        print("exit", typ.__name__)
        return True


class Fut:
    def __await__(self):
        try:
            yield 1
        except ValueError:
            print("delegate", str(1))
            raise


def sub():
    try:
        yield 1
    except KeyError:
        print("sub", str(2))
        raise


def outer():
    n = 0
    with open(__file__) as f:
        yield from sub()
    print("closed", f.closed, n)


async def inner():
    n = 0
    async with CM():
        await Fut()
    return "after", n


c = inner()
c.send(None)
try:
    c.throw(ValueError)
except StopIteration as e:
    print("done", e.value)

g = outer()
next(g)
try:
    g.throw(KeyError)
except KeyError:
    print("raised")

def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
