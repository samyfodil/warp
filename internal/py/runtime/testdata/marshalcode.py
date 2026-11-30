def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))
import marshal, ast, types
src = "def f(x, *, k=2):\n    return x * k\nresult = f(21)\n"
co = compile(src, "mod.py", "exec")
data = marshal.dumps(co)
print(type(data), data[:1] == b'\xe3')
co2 = marshal.loads(data)
print(type(co2).__name__, co2.co_filename, co2.co_name, co2 is co)
ns = {}
exec(co2, ns)
print(ns["result"], ns["f"].__code__.co_varnames, ns["f"](3, k=5))
g = lambda a, b=4: a + b
g2 = types.FunctionType(marshal.loads(marshal.dumps(g.__code__)), {})
print(g2(1, 2), g2.__code__.co_name, g2.__defaults__)
t = ast.parse("x = 1")
t.body[0].value = ast.Constant(value=(1, "two", 3.0))
t = ast.fix_missing_locations(t)
co3 = compile(t, "<ast>", "exec")
ns3 = {}
exec(marshal.loads(marshal.dumps(co3)), ns3)
print(ns3["x"])
print(marshal.loads(marshal.dumps((co, co)))[0] is marshal.loads(marshal.dumps((co, co)))[1])
pair = marshal.loads(marshal.dumps((co, co)))
print(pair[0] is pair[1])
try:
    marshal.loads(data[:20])
except EOFError as e:
    print("EOFError", e)
import types
g = lambda a, b=4, *, c=5: a + b + c
h = types.FunctionType(g.__code__, {})
print(h.__defaults__, h.__kwdefaults__)
try: print(h(1))
except TypeError as e: print(e)
h2 = types.FunctionType(g.__code__, {}, None, (10,))
print(h2.__defaults__, h2.__kwdefaults__)
try: print(h2(1))
except TypeError as e: print(e)
print(h2(1, c=1))
