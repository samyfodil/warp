import sys

class D:
    def __init__(self, n):
        self.n = n
    def __del__(self):
        print("del", self.n)

lst = [D(i) for i in range(3)]
print([sys.getrefcount(e) for e in lst])
del lst
print("after del lst")

def comp_in_function():
    xs = [D(10), D(11)]
    ys = [x for x in xs]
    del ys
    print([sys.getrefcount(x) for x in xs])
    del xs
    print("after del xs")

def for_statement():
    xs = [D(20), D(21)]
    for x in xs:
        pass
    del x
    del xs
    print("after del xs")

def for_then_comp():
    xs = [D(30), D(31)]
    for x in xs:
        pass
    x = None
    ys = [1 for _ in xs]
    del xs
    print("after del xs", ys)

def nested():
    xs = [D(40), D(41)]
    zs = [[a.n for a in xs] for b in xs]
    del xs
    print("after del xs", zs)

def dict_set_gen():
    xs = [D(50), D(51)]
    d = {x.n: 1 for x in xs}
    s = {x.n for x in xs}
    t = sum(x.n for x in xs)
    del xs
    print("after del xs", sorted(d), sorted(s), t)

def for_else():
    xs = [D(60)]
    for x in xs:
        pass
    else:
        print("else")
    del x, xs
    print("after del xs")

def chained(a, b, c):
    return a < D(b).n < c

def raising():
    xs = [D(70), D(71)]
    try:
        for x in xs:
            if x.n == 70:
                raise ValueError
    except ValueError:
        del x, xs
        print("after del xs")

def iterator_freed():
    class It:
        def __init__(self):
            self.i = 0
        def __iter__(self):
            return self
        def __next__(self):
            self.i += 1
            if self.i > 2:
                raise StopIteration
            return self.i
        def __del__(self):
            print("del iterator")
    for v in It():
        pass
    print("after loop", v)
    print([w for w in It()])
    print("after comp")

def async_cases():
    class AIt:
        def __init__(self):
            self.i = 0
        def __aiter__(self):
            return self
        async def __anext__(self):
            self.i += 1
            if self.i > 2:
                raise StopAsyncIteration
            return self.i
        def __del__(self):
            print("del aiter")
    async def main():
        async for v in AIt():
            pass
        else:
            print("async else")
        print("after async for", v)
        print([w async for w in AIt()])
        print("after async comp")
    c = main()
    try:
        c.send(None)
    except StopIteration:
        pass

def break_out():
    class It:
        def __iter__(self):
            return self
        def __next__(self):
            return 1
        def __del__(self):
            print("del endless")
    for v in It():
        break
    print("after break")

comp_in_function()
for_statement()
for_then_comp()
nested()
dict_set_gen()
for_else()
print(chained(1, 5, 9), chained(9, 5, 1))
raising()
iterator_freed()
async_cases()
break_out()
k = [e for e in range(3)]
try:
    print(e)
except NameError as ex:
    print("NameError", ex)
print("end")
