# Prints, as JSON lines, CPython's struct sequence types found in the modules named on the command
# line (as attributes, or the types of attributes, of what sys.get_asyncgen_hooks and
# sys.getwindowsversion return, and of what sys.unraisablehook is passed): {"key": module.name,
# "doc", "nonew" (it has no __new__ of its own: no tp_new), "fields": {name: doc}}.
import importlib
import json
import sys


def structseq(t):
    return isinstance(t, type) and issubclass(t, tuple) and isinstance(t.__dict__.get('n_sequence_fields'), int)


found = {}
for name in sys.argv[1:]:
    mod = importlib.import_module(name)
    values = [getattr(mod, a) for a in dir(mod)]
    if name == 'sys':
        values.append(sys.get_asyncgen_hooks())
        if hasattr(sys, 'getwindowsversion'):
            values.append(sys.getwindowsversion())
        hook = sys.unraisablehook
        sys.unraisablehook = values.append

        class Unraisable:
            def __del__(self):
                raise ValueError

        Unraisable()
        sys.unraisablehook = hook
    for v in values:
        t = v if isinstance(v, type) else type(v)
        if structseq(t):
            found[t.__module__ + '.' + t.__name__] = t
for key in sorted(found):
    t = found[key]
    fields = {n: d.__doc__ for n, d in t.__dict__.items() if type(d).__name__ == 'member_descriptor'}
    print(json.dumps({'key': key, 'doc': t.__doc__, 'nonew': '__new__' not in t.__dict__, 'fields': fields}))
