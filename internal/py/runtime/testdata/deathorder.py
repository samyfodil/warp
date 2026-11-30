log = []

class D:
    def __init__(self, n, *held):
        self.n = n
        self.held = held
    def __del__(self):
        log.append(self.n)

def show(title):
    print(title, log)
    log.clear()

def args3(a, b, c):
    pass
args3(D("a"), D("b"), D("c"))
show("args")

def star(*a, **k):
    pass
star(D("p1"), D("p2"), k1=D("k1"), k2=D("k2"))
show("star")

x = [D("l1"), D("l2"), D("l3")]
del x
show("list")

x = (D("t1"), D("t2"), D("t3"))
del x
show("tuple")

x = {"a": D("d1"), "b": D("d2"), D("dk"): D("d3")}
del x
show("dict")

class Obj:
    pass
o = Obj()
o.first = D("o1")
o.second = D("o2")
o.third = D("o3")
del o
show("instance")

x = D("outer", D("inner1", D("leaf")), D("inner2"))
del x
show("nested")

x = [D("m1", D("m1c")), [D("m2"), D("m3")], D("m4")]
del x
show("mixed")

class Talker:
    def __init__(self, n, other):
        self.n = n
        self.other = other
    def __del__(self):
        log.append("start " + self.n)
        self.other = None
        log.append("end " + self.n)
x = [Talker("T1", D("T1o")), Talker("T2", D("T2o"))]
del x
show("del inside")

class Ender:
    def __init__(self):
        self.a = D("ea")
        self.b = D("eb")
    def __del__(self):
        tmp = self.b
        self.b = None
        log.append("ender")
x = Ender()
del x
show("frame end in __del__")

def locals_order():
    a = D("la")
    b = D("lb")
    c = D("lc")
locals_order()
show("locals")

def ret_tuple():
    return D("r1"), D("r2")
ret_tuple()
show("discarded")
