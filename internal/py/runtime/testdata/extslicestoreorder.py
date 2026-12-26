class D:
    def __init__(self, name):
        self.name = name

    def __del__(self):
        print("del", self.name, len(xs), [x if isinstance(x, int) else x.name for x in xs])


xs = [D("a"), D("b"), D("c"), D("d"), D("e")]
xs[::2] = [1, 2, 3]
print("after step 2")
xs = [D("f"), D("g"), D("h"), D("i")]
xs[::-1] = [5, 6, 7, 8]
print("after step -1")
xs = [D("j"), D("k"), D("l"), D("m"), D("n"), D("o")]
xs[4:0:-2] = (9, 10)
print("after step -2")
xs = [D("p"), D("q"), D("r"), D("s")]
xs[::-1] = xs
print("reversed", [x.name for x in xs])
xs[::2] = xs[1::2]
print("halves", [x.name for x in xs])
xs = [D("t"), D("u"), D("v")]
xs[::-1] = (x for x in xs)
print("gen", [x.name for x in xs])
xs = []
print("end")
