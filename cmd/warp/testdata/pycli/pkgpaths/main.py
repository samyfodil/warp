# Modules beside a script run from another directory: __file__ and __path__ are absolute, under the
# script's directory (sys.path[0]); a namespace subpackage imports through __path__; a module that
# does not compile raises its SyntaxError where it is imported.
import os
import sys

here = os.path.dirname(os.path.abspath(__file__))
print(sys.path[0] == here)
import mypkg
import mypkg.sub
print(mypkg.__file__ == os.path.join(here, "mypkg", "__init__.py"))
print(mypkg.__path__ == [os.path.join(here, "mypkg")])
print(mypkg.sub.__file__ == os.path.join(here, "mypkg", "sub.py"))
import mypkg.ns.leaf
print(list(mypkg.ns.__path__) == [os.path.join(here, "mypkg", "ns")], mypkg.ns.leaf.VALUE)
try:
    import mypkg.broken
except SyntaxError as e:
    print("SyntaxError", e.lineno, os.path.basename(e.filename))
