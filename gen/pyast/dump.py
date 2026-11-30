# Prints, as JSON lines in the order _ast defines them (each base before what derives from it),
# CPython's ast node classes: {"name", "base", "fields": [[name, type, quantifier], ...] or null,
# "attributes": [...] or null, "none": [names set to None on the class], "doc"}, then one line
# {"const": name, "value": int} per module constant. The field types and quantifiers ("", "?",
# "*") come from the class's documented signature, as Python-ast.c writes it from Python.asdl.
import _ast
import json
import re

for name, cls in vars(_ast).items():
    if isinstance(cls, int):
        print(json.dumps({"const": name, "value": cls}))
        continue
    if not isinstance(cls, type) or cls.__module__ != "ast":
        continue
    own = vars(cls)
    base = cls.__bases__[0].__name__ if cls.__bases__[0] is not object else ""
    fields = None
    if "_fields" in own:
        types = {}
        m = re.match(r"\w+\((.*)\)$", (cls.__doc__ or "").split("\n")[0])
        if m and m.group(1):
            for part in m.group(1).split(", "):
                typ, field = part.rsplit(" ", 1)
                q = typ[-1] if typ[-1] in "?*" else ""
                types[field] = (typ.rstrip("?*"), q)
        fields = [[f, types.get(f, ("", ""))[0], types.get(f, ("", ""))[1]] for f in own["_fields"]]
    print(json.dumps({
        "name": name, "base": base, "fields": fields,
        "attributes": list(own["_attributes"]) if "_attributes" in own else None,
        "none": [k for k, v in own.items() if v is None and not k.startswith("__")],
        "doc": cls.__doc__,
    }))
