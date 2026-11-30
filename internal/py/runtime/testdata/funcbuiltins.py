def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))
import types, builtins
ns = {"__builtins__": {"len": lambda s: "A"}}
exec("def f(): return len('x')", ns)
ns["__builtins__"] = {"len": lambda s: "B"}
print(ns["f"](), ns["f"].__builtins__["len"]("q"))
del ns["__builtins__"]
print(ns["f"]())
safe = {"len": lambda s: "S", "__import__": __import__}
exec("import types\ndef f(): return len('x')\ng = types.FunctionType(f.__code__, {})\nr = g()", {"__builtins__": safe})
cap = {}
exec("import types\ndef f(): return len('x')\ng = types.FunctionType(f.__code__, {})\nres = (g(), g.__builtins__ is B)", {"__builtins__": safe, "B": safe}, cap)
print(cap["res"])
d = {"len": lambda s: 1}
ns2 = {"__builtins__": d}
exec("def h(): return len('x')", ns2)
d["len"] = lambda s: 2
print(ns2["h"]())
def k(): return len("abc")
print(k(), k.__builtins__ is builtins.__dict__)
import sys
ns3 = {"__builtins__": {"sys": sys}}
exec("import sys as _s\ndef fr(): return _s._getframe().f_builtins is __builtins__", {"__builtins__": {"__import__": __import__}})
g4 = {"__builtins__": {"__import__": __import__, "print": print}}
exec("import sys\nprint(sys._getframe().f_builtins is __builtins__)", g4)
try:
    exec("def m(): return len('x')\nm()", {"__builtins__": {}})
except NameError as e:
    print("NameError", e)
