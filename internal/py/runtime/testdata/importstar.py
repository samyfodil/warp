import os
import sys
import tempfile


def write(path, text):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w") as f:
        f.write(text)


with tempfile.TemporaryDirectory() as d:
    write(os.path.join(d, "starpkg", "__init__.py"), """
__all__ = ["plain", "sub", "lazy"]
plain = 1
hidden = 2

def __getattr__(name):
    if name == "lazy":
        print("getattr", name)
        return "made lazily"
    raise AttributeError(f"module {__name__!r} has no attribute {name!r}")
""")
    write(os.path.join(d, "starpkg", "sub.py"), "print('importing starpkg.sub')\nvalue = 3\n")
    write(os.path.join(d, "missing", "__init__.py"), "__all__ = ['there', 'nosuch']\nthere = 1\n")
    write(os.path.join(d, "badall", "__init__.py"), "__all__ = ['ok', 5]\nok = 1\n")
    write(os.path.join(d, "noall.py"), "public = 1\n_private = 2\n__dunder__ = 3\n")
    write(os.path.join(d, "ordered.py"), """
__all__ = ["b", "a"]

def __getattr__(name):
    print("getattr", name)
    return name.upper()
""")
    sys.path.insert(0, d)
    try:
        ns = {}
        exec("from starpkg import *", ns)
        print(sorted(k for k in ns if k != "__builtins__"), ns["sub"].value, ns["lazy"])
        print("starpkg.sub" in sys.modules)
        for name in ("missing", "badall"):
            try:
                exec(f"from {name} import *", {})
            except Exception as e:
                print(type(e).__name__, e)
        ns = {}
        exec("from noall import *", ns)
        print(sorted(k for k in ns if k != "__builtins__"))
        ns = {}
        exec("from ordered import *", ns)
        print([k for k in ns if k != "__builtins__"])
        sys.modules["starpkg.blocked"] = None
        sys.modules["starpkg"].__all__.append("blocked")
        try:
            exec("from starpkg import *", {})
        except Exception as e:
            print(type(e).__name__, e)
        sys.modules["starpkg"].__all__.remove("blocked")
        del sys.modules["starpkg.blocked"]
    finally:
        sys.path.remove(d)
from starpkg import *
print(plain, sub.value, lazy)
