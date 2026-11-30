# Code compiled at run time is a unit of its own; a unit nothing runs any more is dropped by the
# collector and its function indexes stay unused, while the functions of the units around it, and of
# units compiled later, keep running their own code.
import gc

keep = []
for i in range(120):
    ns = {}
    exec(f"def f{i}(x):\n    return x + {i}\n", ns)
    if i % 7 == 0:
        keep.append(ns[f"f{i}"])
    del ns
    if i % 25 == 0:
        gc.collect()
gc.collect()
print([f.__name__ for f in keep[:4]], sum(f(1) for f in keep))

later = []
for i in range(30):
    ns = {}
    exec(f"def g(x):\n    def inner(y):\n        return y - {i}\n    return inner(x * {i})\n", ns)
    later.append(ns["g"])
    del ns
    keep.pop() if keep and i % 3 == 0 else None
    gc.collect()
print([g(2) for g in later][:5], sum(g(1) for g in later), sum(f(2) for f in keep))
code = compile("lambda: 41 + 1", "<unitdrop>", "eval")
gc.collect()
print(eval(code)())
