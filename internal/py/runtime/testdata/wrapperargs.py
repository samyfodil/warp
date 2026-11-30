# The argument counts of builtin types' __getitem__ and object's attribute slot wrappers, worded as a
# method (METH_O) or a slot wrapper, where a missing argument crashed the host.
from collections import OrderedDict
class D(dict): pass
class L(list): pass
class T(tuple): pass
class S(str): pass
class B(bytes): pass
class BA(bytearray): pass
for cls, o in ((dict,{}),(D,D()),(OrderedDict,OrderedDict()),(list,[]),(L,L()),(tuple,()),(T,T()),(str,""),(S,S()),(B,B()),(BA,BA())):
    for args in ((), (1, 2)):
        try: cls.__getitem__(o, *args)
        except Exception as e: print(cls.__name__, len(args), type(e).__name__, e)
for f, a in ((object.__delattr__, (object(),)), (object.__getattribute__, (object(),)), (object.__setattr__, (object(), "x")), (object.__getattribute__, (object(), "a", "b"))):
    try: f(*a)
    except Exception as e: print(f.__name__, type(e).__name__, e)
od = OrderedDict(a=1)
print(od["a"], dict.__getitem__(od, "a"))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
