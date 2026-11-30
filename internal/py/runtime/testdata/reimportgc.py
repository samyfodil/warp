# A module imported again reuses its compiled code; a collection before the body function exists
# (here in the spec's cached property, which _init_module_attrs reads) must keep it.
import gc, os, shutil, sys, tempfile
import importlib.machinery

d = tempfile.mkdtemp()
path = os.path.join(d, "reimported.py")
with open(path, "w") as f:
    f.write("def f():\n    return 42\nx = f()\n")

hits = []


class Spec(importlib.machinery.ModuleSpec):
    collect = False

    @property
    def cached(self):
        if Spec.collect:
            hits.append(1)
            gc.collect()
        return None

    @cached.setter
    def cached(self, v):
        pass


class Finder:
    @classmethod
    def find_spec(cls, name, target=None, *args):
        if name != "reimported":
            return None
        s = Spec(name, importlib.machinery.SourceFileLoader(name, path), origin=path)
        s.has_location = True
        return s


sys.meta_path.insert(0, Finder)
import reimported
print(reimported.x)
del sys.modules["reimported"], reimported
Spec.collect = True
import reimported
print(reimported.x, len(hits))
sys.meta_path.remove(Finder)
shutil.rmtree(d)
