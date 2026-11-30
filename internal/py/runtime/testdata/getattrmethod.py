# A method load on an instance whose class has a __getattr__ reads the attribute as an attribute
# read does: a property raising AttributeError falls back to __getattr__ there too.


class D:
    @property
    def p(self):
        raise AttributeError("no p")

    def __getattr__(self, name):
        return lambda: "getattr " + name

    def m(self):
        return "m"


d = D()
print(d.p())
print(d.m())
print(d.q())
print(type(d.m).__name__)


class E:
    @property
    def p(self):
        raise AttributeError("no p")


for get in (lambda: E().p(), lambda: E().p):
    try:
        get()
    except AttributeError as e:
        print("AttributeError", e, e.name)


class F(D):
    def __getattribute__(self, name):
        if name == "p":
            raise AttributeError("F no p")
        return object.__getattribute__(self, name)


print(F().p(), F().m())
