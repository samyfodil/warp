# Prints the __dict__ of every builtin type CPython defines in builtins or itertools, and of EXTRA's, in order, as JSON lines
# (and last, {"stdlib": sys.stdlib_module_names}):
# {"type": name, "basetype": can it be subclassed, "layout": [tp_basicsize, tp_itemsize, tp_dictoffset,
# tp_weaklistoffset, tp_base's name], "flags": tp_flags} starts a type; each entry is {"name", "kind", "value"?, "doc"?, "sig"?}, kind being
# the entry's type name, value a plain str, int, None or tuple's value, doc and sig the entry's
# __doc__ and __text_signature__ when it has them.
import functools
import itertools
import json

def walk(t, seen, out):
    for s in type.__subclasses__(t):
        if s not in seen:
            seen.add(s)
            out.append(s)
            walk(s, seen, out)

seen, alltypes = {object}, [object]
walk(object, seen, alltypes)
# C types of other modules that warp implements natively, by module and qualified name.
EXTRA = ['functools.partial', 'weakref.ReferenceType', 'weakref.ProxyType', 'weakref.CallableProxyType']
for t in sorted(alltypes, key=lambda t: t.__qualname__):
    if t.__module__ not in ('builtins', 'itertools') and t.__module__ + '.' + t.__qualname__ not in EXTRA:
        continue
    base = t.__base__.__name__ if t.__base__ is not None else ""
    print(json.dumps({"type": t.__name__, "basetype": bool(t.__flags__ & (1 << 10)),
                      "layout": [t.__basicsize__, t.__itemsize__, t.__dictoffset__, t.__weakrefoffset__, base],
                      "flags": t.__flags__}))
    for name, v in t.__dict__.items():
        e = {"name": name, "kind": type(v).__name__}
        if isinstance(v, (str, int, tuple, type(None))):
            e["value"] = v
        else:
            if isinstance(v, staticmethod):
                v = v.__func__
            d = getattr(v, '__doc__', None)
            if isinstance(d, str):
                e["doc"] = d
            s = getattr(v, '__text_signature__', None)
            if isinstance(s, str):
                e["sig"] = s
        print(json.dumps(e))
import sys
# The flags of the types CPython's C modules define (built in, or extension modules beside the
# stdlib), by module and qualified name: {"ctype": "collections.deque", "flags": tp_flags}.
import importlib.machinery
ctypes = {}
for name in sorted(sys.stdlib_module_names):
    if name in sys.builtin_module_names:
        pass
    else:
        spec = importlib.machinery.PathFinder.find_spec(name)
        if spec is None or not isinstance(spec.loader, importlib.machinery.ExtensionFileLoader):
            continue
    try:
        m = __import__(name)
    except Exception:
        continue
    for v in vars(m).values():
        if isinstance(v, type) and v.__module__ not in ('builtins', 'itertools'):
            ctypes.setdefault(v.__module__ + "." + v.__qualname__, v.__flags__)
for k in sorted(ctypes):
    print(json.dumps({"ctype": k, "flags": ctypes[k]}))
print(json.dumps({"stdlib": sorted(sys.stdlib_module_names)}))
