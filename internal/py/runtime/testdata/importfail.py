import os, sys, tempfile, threading, time, importlib

# Imports other threads wait for that fail, or whose module leaves sys.modules: what each thread
# gets, an exception or the module, stays alive while the module locks are let go.
sys.setswitchinterval(0.0001)
d = tempfile.mkdtemp()
sys.path.insert(0, d)

class Yield:
    def find_spec(self, name, path, target=None):
        if name.startswith("failmod"):
            time.sleep(0.0005)
        return None
sys.meta_path.insert(0, Yield())

def write(name, body):
    with open(os.path.join(d, name + ".py"), "w") as f:
        f.write(body)
    importlib.invalidate_caches()

def run(n, fn):
    seen = set()
    def task(i):
        try:
            seen.add(fn(i))
        except Exception as e:
            seen.add(type(e).__name__ + ": " + str(e))
    ts = [threading.Thread(target=task, args=(i,)) for i in range(n)]
    for t in ts:
        t.start()
    for t in ts:
        t.join()
    return sorted(seen)

def load(name, i):
    return importlib.import_module(name) if i % 2 else __import__(name)

for r in range(3):
    def missing(i):
        try:
            load("failmod_missing_%d_%d" % (r, i % 3), i)
        except ModuleNotFoundError as e:
            return "missing " + e.name[:15]
    print("missing:", run(10, missing))

    raising = "failmod_raise_%d" % r
    write(raising, "import time\ntime.sleep(0.003)\nraise ValueError('boom ' + __name__[-1])\n")
    def raises(i):
        m = load(raising, i)
        return "module %s %s" % (m.__name__ == raising, hasattr(m, "x"))
    out = run(10, raises)
    print("raising:", [s for s in out if s.startswith("ValueError")], set(out) <= {"ValueError: boom %d" % r, "module True False"})

    gone = "failmod_gone_%d" % r
    write(gone, "import sys, time\ntime.sleep(0.003)\nx = [1, 2, 3]\ndel sys.modules[__name__]\n")
    def leaves(i):
        m = load(gone, i)
        return "module %s %s" % (m.__name__ == gone, m.x)
    out = run(10, leaves)
    print("gone:", set(out) <= {"KeyError: '%s'" % gone, "module True [1, 2, 3]"}, gone in sys.modules)
