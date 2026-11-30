import sys


def acc(n):
    t = 0
    for i in range(n):
        t += i
    return t


print(acc(10))


class Proxy:
    def __init__(self, target):
        object.__setattr__(self, "target", target)
        object.__setattr__(self, "log", [])

    def __getattr__(self, name):
        self.log.append("get " + name)
        return getattr(self.target, name)

    def __setattr__(self, name, value):
        self.log.append("set " + name)
        setattr(self.target, name, value)

    def __delattr__(self, name):
        self.log.append("del " + name)
        delattr(self.target, name)


class Target:
    def __init__(self):
        self.x = 1


t = Target()
p = Proxy(t)
print(p.x)
p.y = 5
print(t.y, p.y)
del p.y
print(hasattr(t, "y"), p.log)


class Lazy:
    def __getattr__(self, name):
        if name.startswith("compute_"):
            return name[8:] * 2
        raise AttributeError(name)


lz = Lazy()
print(lz.compute_ab, getattr(lz, "missing", "default"), hasattr(lz, "nope"))


class Frozen:
    def __setattr__(self, name, value):
        raise AttributeError("frozen")


try:
    Frozen().a = 1
except AttributeError as e:
    print(e)


class Logged:
    def __setattr__(self, name, value):
        super().__setattr__(name, value * 2)


lg = Logged()
lg.v = 21
print(lg.v)
print("to stderr", file=sys.stderr)
sys.stderr.write("also stderr\n")
print("done")
sys.exit(0)
print("not reached")
