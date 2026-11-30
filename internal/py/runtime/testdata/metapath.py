def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))
import sys, importlib.abc, importlib.util, types, os, zipfile, tempfile
class Finder(importlib.abc.MetaPathFinder, importlib.abc.Loader):
    def find_spec(self, name, path, target=None):
        if name.startswith("virt"):
            return importlib.util.spec_from_loader(name, self, is_package=(name == "virt"))
        return None
    def create_module(self, spec): return None
    def exec_module(self, mod):
        mod.value = "made " + mod.__name__
sys.meta_path.insert(0, Finder())
import virt, virt.sub
print(virt.value, virt.sub.value, virt.sub.__spec__.loader.__class__.__name__, virt.__path__)
class Shadow:
    @classmethod
    def find_spec(cls, name, path, target=None):
        if name == "json":
            return importlib.util.spec_from_loader(name, Finder())
sys.meta_path.insert(0, Shadow)
sys.modules.pop("json", None)
import json
print(json.value)
sys.meta_path.remove(Shadow)
d = tempfile.mkdtemp()
with zipfile.ZipFile(os.path.join(d, "p.zip"), "w") as z:
    z.writestr("zpkg/__init__.py", "A = 1\n")
    z.writestr("zpkg/mod.py", "from . import A\nB = A + 1\n")
sys.path.insert(0, os.path.join(d, "p.zip"))
import zpkg.mod
print(zpkg.mod.B, zpkg.__file__.endswith(os.path.join("p.zip", "zpkg", "__init__.py")))
hooked = []
def hook(entry):
    if entry.endswith(".fake"):
        hooked.append(entry)
        class F:
            def find_spec(self, name, target=None):
                return importlib.util.spec_from_loader(name, Finder()) if name == "fakemod" else None
        return F()
    raise ImportError
sys.path_hooks.insert(0, hook)
sys.path.insert(0, "/nowhere.fake")
sys.path_importer_cache.clear()
import fakemod
print(fakemod.value, hooked)
try:
    import os.path.nope
except ModuleNotFoundError as e:
    print(e)
try:
    import nosuchmod_xyz
except ModuleNotFoundError as e:
    print(e, e.name)
