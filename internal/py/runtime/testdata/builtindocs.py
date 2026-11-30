# Builtin functions carry CPython's __doc__ and __text_signature__ (gen/pysigs): the module-level
# ones as builtin types' methods do.
import math
import os
import time

for f in (len, print, sorted, divmod, iter, math.sqrt, math.hypot, os.getcwd, os.stat, time.monotonic, dict.get, str.split):
    print(f.__qualname__, repr(f.__text_signature__), repr((f.__doc__ or "").splitlines()[0][:60] if f.__doc__ else f.__doc__))
import builtins
print(sorted(n for n in dir(builtins) if type(getattr(builtins, n)).__name__ == "builtin_function_or_method" and getattr(builtins, n).__text_signature__ is None))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
