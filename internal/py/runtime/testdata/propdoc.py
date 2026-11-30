def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))


class A:
    def g(self):
        "getter doc"
        return 1
    p = property(g)
    q = property(g, doc="explicit")
    r = property(lambda s: 2)
    def s2(self, v):
        "setter doc"
    p2 = p.setter(s2)
    def g2(self):
        "new getter doc"
    p3 = p.getter(g2)
    q2 = q.getter(g2)
print(A.p.__doc__, A.q.__doc__, A.r.__doc__, A.p2.__doc__, A.p3.__doc__, A.q2.__doc__)
A.p.__doc__ = "changed"
print(A.p.__doc__, A().p)
import collections
P = collections.namedtuple("P", "x y")
P.x.__doc__ = "the x"
print(P.x.__doc__, P(1, 2).x)
sm = staticmethod(len)
sm.__doc__ = "sm doc"
print(sm.__doc__)
